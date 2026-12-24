package repositories

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// UserWithdrawalRepository は repository.UserWithdrawalRepository の GORM 実装。
type UserWithdrawalRepository struct {
	db *gorm.DB
}

func NewUserWithdrawalRepository(db *gorm.DB) *UserWithdrawalRepository {
	return &UserWithdrawalRepository{db: db}
}

func (r *UserWithdrawalRepository) Withdraw(userID uint, now time.Time, build repository.WithdrawalRecordBuilder) error {
	return r.withdraw(context.Background(), userID, now, nil, false, build)
}

// WithdrawStaleGuest は、一覧を取ってから退会させるまでの間に、本登録したゲストや使われたゲストを消さないよう、
// 退会のトランザクションの中で掃除の条件を確かめ直す(SOCAIAGENT-689)。条件は ListStaleGuestIDs と同じ。
// 最終更新も is_guest=1・非管理者・未退会の条件付きにし、本登録や管理者付与と重なったら RowsAffected=0 で巻き戻す（SOCAIAGENT-721）。
func (r *UserWithdrawalRepository) WithdrawStaleGuest(ctx context.Context, userID uint, cutoff, now time.Time, build repository.WithdrawalRecordBuilder) error {
	return r.withdraw(ctx, userID, now, func(tx *gorm.DB, user *models.User) error {
		if !user.IsGuest || user.IsAdmin || !user.CreatedAt.Before(cutoff) {
			return repository.ErrNotStaleGuest
		}
		var recent int64
		if err := tx.Model(&models.UserRefreshToken{}).
			Where("user_id = ? AND created_at >= ?", userID, cutoff).
			Count(&recent).Error; err != nil {
			return err
		}
		if recent > 0 {
			return repository.ErrNotStaleGuest
		}
		return nil
	}, true, build)
}

// withdraw は論理退会の本体。check が nil でなければ、退会済みの確認のあとに呼び、エラーなら巻き戻す。
// requireStillGuest が true のとき、ユーザー更新は is_guest=1・非管理者・未退会の行に限る（SOCAIAGENT-721）。
func (r *UserWithdrawalRepository) withdraw(ctx context.Context, userID uint, now time.Time, check func(tx *gorm.DB, user *models.User) error, requireStillGuest bool, build repository.WithdrawalRecordBuilder) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.First(&user, userID).Error; err != nil {
			return err
		}
		if user.IsWithdrawn() {
			return repository.ErrAlreadyWithdrawn
		}
		if check != nil {
			if err := check(tx, &user); err != nil {
				return err
			}
		}
		email := user.Email

		keys, err := collectUserObjectKeys(tx, userID)
		if err != nil {
			return err
		}

		record := build(&user, keys)
		if err := tx.Create(&record).Error; err != nil {
			return err
		}

		// 元のメールアドレスの仮登録（本登録が完了する前に作られた行）を消す。
		// 下でメールをスクランブルすると、パージ時には元のアドレスが分からず消せなくなる（#2140 のレビュー）。
		// 消せなければ退会全体を巻き戻す（個人情報を残したまま退会済みにしない）。0件は正常。
		if err := tx.Where("email = ?", email).Delete(&models.PendingRegistration{}).Error; err != nil {
			return fmt.Errorf("delete pending registrations: %w", err)
		}

		// 読んだスナップショットの Save ではなく条件付き Updates にする（SOCAIAGENT-721）。
		// 判定後に本登録が進むと古いゲスト行で上書き退会してしまうため、書き込み時点でも
		// ゲストかつ未退会であることを要求し、0件なら退会記録ごと巻き戻す。
		// 学習利用の同意は書かない（#2168）。
		if err := applyLogicalWithdrawal(tx, userID, now, requireStillGuest); err != nil {
			return err
		}

		// 全端末のリフレッシュトークンを即時失効させる（self/admin 両経路 #616）
		return tx.Model(&models.UserRefreshToken{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Update("revoked_at", now).Error
	})
}

// applyLogicalWithdrawal は論理退会の印とログイン不能化を条件付きで書く。
// requireStillGuest なら is_guest=1 かつ is_admin=0 も要求する。
// 読取り後に本登録、または管理者付与が進むと 0 件になり、退会記録ごと巻き戻す（SOCAIAGENT-721）。
func applyLogicalWithdrawal(tx *gorm.DB, userID uint, now time.Time, requireStillGuest bool) error {
	q := tx.Model(&models.User{}).Where("id = ? AND withdrawn_at IS NULL", userID)
	if requireStillGuest {
		q = q.Where("is_guest = ? AND is_admin = ?", true, false)
	}
	res := q.Updates(map[string]any{
		"withdrawn_at":              now,
		"email":                     fmt.Sprintf("withdrawn+%d@deleted.invalid", userID),
		"password":                  "",
		"oauth_provider":            "",
		"oauth_id":                  "",
		"email_verification_token":  "",
		"password_reset_token_hash": nil,
		"is_admin":                  false,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		if requireStillGuest {
			return repository.ErrNotStaleGuest
		}
		return repository.ErrAlreadyWithdrawn
	}
	return nil
}

func (r *UserWithdrawalRepository) HardDeleteUser(userID uint, collectiveAnonymousID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		return hardDeleteUserData(tx, userID, collectiveAnonymousID)
	})
}

func (r *UserWithdrawalRepository) ListDueWithdrawals(now time.Time) ([]models.WithdrawnUser, error) {
	var due []models.WithdrawnUser
	if err := r.db.Where("purged_at IS NULL AND purge_after <= ?", now).Find(&due).Error; err != nil {
		return nil, err
	}
	return due, nil
}

func (r *UserWithdrawalRepository) ListPendingWithdrawals() ([]models.WithdrawnUser, error) {
	var pending []models.WithdrawnUser
	if err := r.db.Where("purged_at IS NULL").Find(&pending).Error; err != nil {
		return nil, err
	}
	return pending, nil
}

func (r *UserWithdrawalRepository) MarkPurged(withdrawnUserID uint, at time.Time) error {
	return r.db.Model(&models.WithdrawnUser{}).Where("id = ?", withdrawnUserID).Updates(map[string]any{
		"purged_at": at,
	}).Error
}

// ListStaleGuestIDs は掃除対象のゲストの ID を返す(SOCAIAGENT-689)。
// 「最終利用」は列を足さず、リフレッシュトークンの発行日時で測る(ゲストは使うたびにローテーションで発行される)。
// トークンが1本も無いゲストは作成日時で測る。
// ponytail: users.is_guest に索引は無い。日次1回・件数上限つきなので全件走査で足りる。重くなったら索引を足す。
func (r *UserWithdrawalRepository) ListStaleGuestIDs(ctx context.Context, cutoff time.Time, limit int) ([]uint, error) {
	// GORM は Limit(-1) を「上限なし」と解釈するので、0 以下はここで弾く。
	if limit <= 0 {
		return nil, fmt.Errorf("limit は 1 以上を指定してください: %d", limit)
	}
	var ids []uint
	err := r.db.WithContext(ctx).Model(&models.User{}).
		Where("is_guest = ? AND is_admin = ? AND withdrawn_at IS NULL AND created_at < ?", true, false, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM user_refresh_tokens t WHERE t.user_id = users.id AND t.created_at >= ?)", cutoff).
		Order("id").
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, err
}

func (r *UserWithdrawalRepository) FindWithdrawalState(userID uint) (*models.User, bool, error) {
	var user models.User
	if err := r.db.Select("id", "withdrawn_at", "user_token_not_before").First(&user, userID).Error; err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &user, true, nil
}

func hardDeleteUserData(tx *gorm.DB, userID uint, collectiveAnonymousID string) error {
	var user models.User
	if err := tx.First(&user, userID).Error; err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return err
	}

	// 利用規約・プライバシーポリシーの同意は、学生本人の物理パージまで保持する。
	if err := tx.Where("subject_type = ? AND subject_id = ?", models.TermsSubjectUser, userID).Delete(&models.TermsConsent{}).Error; err != nil {
		return err
	}

	// 個人の AI 利用上限。scope_id は外部キーを持てないので明示的に消す。
	if err := tx.Where("scope = ? AND scope_id = ?", models.AIBudgetScopeUser, userID).Delete(&models.AIBudgetSetting{}).Error; err != nil {
		return err
	}

	// リフレッシュトークンを削除（#616）
	if err := tx.Where("user_id = ?", userID).Delete(&models.UserRefreshToken{}).Error; err != nil {
		return err
	}

	sessionIDs, err := collectUserSessionIDs(tx, userID)
	if err != nil {
		return err
	}
	if len(sessionIDs) > 0 {
		if err := tx.Where("session_id IN ?", sessionIDs).Delete(&models.SessionValidation{}).Error; err != nil {
			return err
		}
	}

	interviewSessionIDs, err := collectInterviewSessionIDs(tx, userID)
	if err != nil {
		return err
	}
	if len(interviewSessionIDs) > 0 {
		if err := tx.Where("interview_session_id IN ?", interviewSessionIDs).Delete(&models.RealtimeUsageLog{}).Error; err != nil {
			return err
		}
		if err := tx.Where("session_id IN ?", interviewSessionIDs).Delete(&models.InterviewUtterance{}).Error; err != nil {
			return err
		}
		if err := tx.Where("session_id IN ?", interviewSessionIDs).Delete(&models.InterviewReport{}).Error; err != nil {
			return err
		}
		if err := tx.Where("session_id IN ?", interviewSessionIDs).Delete(&models.InterviewQuestionState{}).Error; err != nil {
			return err
		}
	}

	resumeDocumentIDs, err := collectResumeDocumentIDs(tx, userID)
	if err != nil {
		return err
	}
	if len(resumeDocumentIDs) > 0 {
		resumeReviewIDs, err := collectResumeReviewIDs(tx, resumeDocumentIDs)
		if err != nil {
			return err
		}
		if len(resumeReviewIDs) > 0 {
			if err := tx.Where("review_id IN ?", resumeReviewIDs).Delete(&models.ResumeReviewItem{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("document_id IN ?", resumeDocumentIDs).Delete(&models.ResumeTextBlock{}).Error; err != nil {
			return err
		}
		if err := tx.Where("document_id IN ?", resumeDocumentIDs).Delete(&models.ResumeReview{}).Error; err != nil {
			return err
		}
	}

	// 本選考の面接と選考ステップ（SOCAIAGENT-911）。応募への FK CASCADE でも消えるが、依存を暗黙にしない。
	// 面接リンクと面接日時を持つので、応募より先に消す。
	for _, m := range []any{&models.SelectionInterview{}, &models.ApplicationStage{}} {
		if err := deleteByUserApplications(tx, userID, m); err != nil {
			return err
		}
	}

	deletes := []any{
		&models.ChatMessage{},
		&models.AIGeneratedQuestion{},
		&models.ConversationContext{},
		&models.UserWeightScore{},
		// 成長の記録（SOCAIAGENT-601）。スコアの写しなので退会後に残さない
		&models.UserGrowthSnapshot{},
		// 再計算の控え（#1770）。scores_json にスコアを丸ごと持つので、退会後に残さない
		&models.UserScoreRecalculationSnapshot{},
		&models.UserAnalysisProgress{},
		&models.UserEmbedding{},
		&models.VariantAssignment{},
		// 推薦へのフィードバック（SOCAIAGENT-670）。推薦（user_company_matches）への FK があるので、推薦より先に消す
		&models.UserMatchFeedback{},
		&models.UserCompanyMatch{},
		&models.ApplicationStatusEvent{},
		&models.UserApplicationStatus{},
		&models.CompanyReview{},
		&models.ResumeDocument{},
		&models.InterviewSession{},
		&models.InterviewVideo{},
		&models.RealtimeUsageLog{},
		&models.ScheduleEvent{},
		&models.SkillScore{},
		&models.GitHubRepoSummary{},
		&models.GitHubLanguageStat{},
		&models.GitHubRepo{},
		&models.GitHubProfile{},
		&models.UserGoogleToken{},
		// 適性検査（#1678）。回答は assessment_sessions の FK CASCADE で消える
		&models.AssessmentResult{},
		&models.AssessmentSession{},
		// ES添削（#1531）。ES本文・改善文を持つので明示的に消す。
		// users への FK CASCADE でも落ちるが、依存を暗黙にしない。
		&models.ESReview{},
		// アプリ内通知（#2033）。先生の案内文や企業名を含むので、退会後に残さない（users への FK は無い）。
		&models.Notification{},
		&models.NotificationSetting{},
		// 学習利用の同意の履歴（#2168）。users への FK CASCADE でも落ちるが、依存を暗黙にしない。
		&models.TrainingConsentEvent{},
		// 企業研究AIチャットの1日の質問回数（SOCAIAGENT-724）。users への FK CASCADE でも落ちるが、依存を暗黙にしない。
		&models.CompanyResearchChatQuota{},
		// お問い合わせ（SOCAIAGENT-895）。名前・メール・本文を持つ。users への FK CASCADE でも落ちるが、依存を暗黙にしない。
		&models.ContactInquiry{},
		// 技術の自己評価（SOCAIAGENT-920）。users への FK CASCADE でも落ちるが、依存を暗黙にしない。
		&models.UserTechnology{},
	}
	for _, m := range deletes {
		if err := tx.Where("user_id = ?", userID).Delete(m).Error; err != nil {
			return err
		}
	}
	// 相談の発言（#2028）。本文を持ち、案内・ユーザーへの FK が無いので、案内より先に明示的に消す。
	// 本人が書いた発言と、本人が生徒・送信教員である案内のスレッドの発言を両方消す。
	if err := tx.Where(
		"author_user_id = ? OR guidance_id IN (SELECT id FROM teacher_student_guidances WHERE student_user_id = ? OR teacher_user_id = ?)",
		userID, userID, userID,
	).Delete(&models.GuidanceMessage{}).Error; err != nil {
		return err
	}
	// 教員案内は生徒・送信教員のどちらとして退会しても本文が残らないよう両側で消す
	if err := tx.Where("student_user_id = ? OR teacher_user_id = ?", userID, userID).Delete(&models.TeacherStudentGuidance{}).Error; err != nil {
		return err
	}
	// organization_memberships は users への FK があるため、ユーザー削除前に除去する
	if err := tx.Where("user_id = ?", userID).Delete(&models.OrganizationMembership{}).Error; err != nil {
		return err
	}
	if err := tx.Where("anonymous_user_id = ?", collectiveAnonymousID).Delete(&models.CollectiveInsightLog{}).Error; err != nil {
		return err
	}
	// 退会時にスクランブル済みメールだが、念のため元パターンでも消す。
	// 仮登録にはメールアドレスが入っているので、消せなければ全体を巻き戻し、次回のパージで再試行する。
	// 握りつぶすとコミットされ、物理削除したのに仮登録だけが残る（#2001）。0件は正常（Delete はエラーにならない）。
	if err := tx.Where("email = ? OR email LIKE ?", user.Email, fmt.Sprintf("withdrawn+%d@%%", userID)).Delete(&models.PendingRegistration{}).Error; err != nil {
		return fmt.Errorf("delete pending registrations: %w", err)
	}
	return tx.Delete(&models.User{}, userID).Error
}

// collectUserObjectKeys はユーザーが持つオブジェクト(面接動画・履歴書)の保存先を、
// 保存されているままの文字列で返す。S3 の URI からキーへの正規化と重複排除は、DB の外の手順。
func collectUserObjectKeys(tx *gorm.DB, userID uint) ([]string, error) {
	var out []string

	var videos []models.InterviewVideo
	if err := tx.Where("user_id = ?", userID).Find(&videos).Error; err != nil {
		return nil, err
	}
	for _, v := range videos {
		out = append(out, v.DriveFileID)
	}

	var docs []models.ResumeDocument
	if err := tx.Where("user_id = ?", userID).Find(&docs).Error; err != nil {
		return nil, err
	}
	for _, d := range docs {
		out = append(out, d.StoredPath, d.NormalizedPath, d.AnnotatedPath)
	}
	return out, nil
}

func collectUserSessionIDs(tx *gorm.DB, userID uint) ([]string, error) {
	sessions := map[string]struct{}{}
	collect := func(model any) error {
		var ids []string
		if err := tx.Model(model).
			Where("user_id = ?", userID).
			Distinct().
			Pluck("session_id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if id != "" {
				sessions[id] = struct{}{}
			}
		}
		return nil
	}

	if err := collect(&models.ChatMessage{}); err != nil {
		return nil, err
	}
	if err := collect(&models.UserWeightScore{}); err != nil {
		return nil, err
	}
	if err := collect(&models.ConversationContext{}); err != nil {
		return nil, err
	}
	if err := collect(&models.AIGeneratedQuestion{}); err != nil {
		return nil, err
	}
	if err := collect(&models.UserAnalysisProgress{}); err != nil {
		return nil, err
	}
	if err := collect(&models.UserEmbedding{}); err != nil {
		return nil, err
	}
	if err := collect(&models.UserCompanyMatch{}); err != nil {
		return nil, err
	}
	if err := collect(&models.VariantAssignment{}); err != nil {
		return nil, err
	}
	if err := collect(&models.ResumeDocument{}); err != nil {
		return nil, err
	}

	result := make([]string, 0, len(sessions))
	for id := range sessions {
		result = append(result, id)
	}
	return result, nil
}

func collectInterviewSessionIDs(tx *gorm.DB, userID uint) ([]uint, error) {
	var sessionIDs []uint
	if err := tx.Model(&models.InterviewSession{}).
		Where("user_id = ?", userID).
		Pluck("id", &sessionIDs).Error; err != nil {
		return nil, err
	}
	return sessionIDs, nil
}

func collectResumeDocumentIDs(tx *gorm.DB, userID uint) ([]uint, error) {
	var documentIDs []uint
	if err := tx.Model(&models.ResumeDocument{}).
		Where("user_id = ?", userID).
		Pluck("id", &documentIDs).Error; err != nil {
		return nil, err
	}
	return documentIDs, nil
}

func collectResumeReviewIDs(tx *gorm.DB, documentIDs []uint) ([]uint, error) {
	var reviewIDs []uint
	if err := tx.Model(&models.ResumeReview{}).
		Where("document_id IN ?", documentIDs).
		Pluck("id", &reviewIDs).Error; err != nil {
		return nil, err
	}
	return reviewIDs, nil
}

// deleteByUserApplications は userID の応募にぶら下がる行（application_id を持つテーブル）を消す。
func deleteByUserApplications(tx *gorm.DB, userID uint, model any) error {
	applicationIDs := tx.Model(&models.UserApplicationStatus{}).Select("id").Where("user_id = ?", userID)
	return tx.Where("application_id IN (?)", applicationIDs).Delete(model).Error
}
