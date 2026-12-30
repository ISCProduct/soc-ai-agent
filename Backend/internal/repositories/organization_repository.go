package repositories

import (
	"Backend/internal/models"
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OrganizationRepository struct {
	db *gorm.DB
}

func NewOrganizationRepository(db *gorm.DB) *OrganizationRepository {
	return &OrganizationRepository{db: db}
}

// NamesByIDs は組織IDから組織名を引く（管理画面の表示用）。
func (r *OrganizationRepository) NamesByIDs(ctx context.Context, ids []uint) (map[uint]string, error) {
	out := map[uint]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var orgs []models.Organization
	if err := r.db.WithContext(ctx).Select("id", "name").Where("id IN ?", ids).Find(&orgs).Error; err != nil {
		return nil, err
	}
	for _, o := range orgs {
		out[o.ID] = o.Name
	}
	return out, nil
}

func (r *OrganizationRepository) Create(org *models.Organization) error {
	return r.db.Create(org).Error
}

func (r *OrganizationRepository) Update(org *models.Organization) error {
	return r.db.Save(org).Error
}

func (r *OrganizationRepository) FindByID(id uint) (*models.Organization, error) {
	var org models.Organization
	if err := r.db.First(&org, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &org, nil
}

func (r *OrganizationRepository) FindBySlug(slug string) (*models.Organization, error) {
	var org models.Organization
	if err := r.db.Where("slug = ?", slug).First(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &org, nil
}

// ListWithEmailDomains はメールのドメインを設定した学園を返す（SOCAIAGENT-987）。学園の数は少ないので全件を返す。
func (r *OrganizationRepository) ListWithEmailDomains(ctx context.Context) ([]models.Organization, error) {
	return findOrgsWithEmailDomains(r.db.WithContext(ctx))
}

func findOrgsWithEmailDomains(db *gorm.DB) ([]models.Organization, error) {
	var orgs []models.Organization
	err := db.Where("email_domains <> ''").Order("id ASC").Find(&orgs).Error
	return orgs, err
}

// ListSchoolsWithEmailDomains はメールのドメインを設定した学校を返す（SOCAIAGENT-989）。
func (r *OrganizationRepository) ListSchoolsWithEmailDomains(ctx context.Context) ([]models.School, error) {
	return findSchoolsWithEmailDomains(r.db.WithContext(ctx))
}

func findSchoolsWithEmailDomains(db *gorm.DB) ([]models.School, error) {
	var schools []models.School
	err := db.Where("email_domains <> ''").Order("id ASC").Find(&schools).Error
	return schools, err
}

// lockOrganizations は学園・学校のドメインの更新を直列にする（SOCAIAGENT-987・989）。
// 学園の全行を FOR UPDATE で取り、トランザクションが終わるまで、同じロックを取る別の更新を待たせる。
// 学園の保存（UpdateLocked）も学校の保存（UpdateSchoolLocked）も、先頭で同じロックを取ってから学園・学校を読む。
// ponytail: 学園の全行を取るので、学園・学校の更新どうしは学園をまたいで1件ずつになる（システム管理者の操作だけで頻度は低い）。
func lockOrganizations(tx *gorm.DB) error {
	var ids []uint
	return tx.Raw("SELECT id FROM organizations ORDER BY id FOR UPDATE").Scan(&ids).Error
}

// UpdateLocked は学園 id を更新する。ロックを取ってから最新の行とドメインを設定した学園・学校を読み、apply で値を変えて
// 重複を確かめ、通れば保存する。ドメインを含まない更新も同じ道を通す。先に読んだ古い行で保存すると、
// 間に入った別の保存（ドメインや名前）を古い値で消してしまうため。学園が無ければ nil, nil。
func (r *OrganizationRepository) UpdateLocked(ctx context.Context, id uint,
	apply func(org *models.Organization, orgsWithDomains []models.Organization, schoolsWithDomains []models.School) error) (*models.Organization, error) {
	var org *models.Organization
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrganizations(tx); err != nil {
			return err
		}
		var row models.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		orgs, err := findOrgsWithEmailDomains(tx)
		if err != nil {
			return err
		}
		schools, err := findSchoolsWithEmailDomains(tx)
		if err != nil {
			return err
		}
		if err := apply(&row, orgs, schools); err != nil {
			return err
		}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		org = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return org, nil
}

// UpdateSchoolLocked は学校 id を更新する。学園の保存と同じロックを先に取り、最新の学校の行と
// ドメインを設定した学園・学校を読んで apply で確かめ、通れば保存する。学校が無ければ nil, nil。
func (r *OrganizationRepository) UpdateSchoolLocked(ctx context.Context, id uint,
	apply func(school *models.School, orgsWithDomains []models.Organization, schoolsWithDomains []models.School) error) (*models.School, error) {
	var school *models.School
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrganizations(tx); err != nil {
			return err
		}
		var row models.School
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		orgs, err := findOrgsWithEmailDomains(tx)
		if err != nil {
			return err
		}
		schools, err := findSchoolsWithEmailDomains(tx)
		if err != nil {
			return err
		}
		if err := apply(&row, orgs, schools); err != nil {
			return err
		}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		school = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return school, nil
}

// FindUserSchool は利用者の school_id の学校を返す。未設定・学校が無ければ nil, nil。
func (r *OrganizationRepository) FindUserSchool(ctx context.Context, userID uint) (*models.School, error) {
	var school models.School
	err := r.db.WithContext(ctx).Joins("JOIN users ON users.school_id = schools.id").
		Where("users.id = ?", userID).First(&school).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &school, nil
}

func (r *OrganizationRepository) List(limit, offset int) ([]models.Organization, int64, error) {
	if limit <= 0 {
		limit = 25
	}
	var total int64
	if err := r.db.Model(&models.Organization{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orgs []models.Organization
	if err := r.db.Order("id ASC").Limit(limit).Offset(offset).Find(&orgs).Error; err != nil {
		return nil, 0, err
	}
	return orgs, total, nil
}

func (r *OrganizationRepository) UpdateMembership(m *models.OrganizationMembership) error {
	return r.db.Save(m).Error
}

func (r *OrganizationRepository) FindMembership(organizationID, userID uint) (*models.OrganizationMembership, error) {
	var m models.OrganizationMembership
	if err := r.db.Where("organization_id = ? AND user_id = ?", organizationID, userID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *OrganizationRepository) FindMembershipByUserID(userID uint) (*models.OrganizationMembership, error) {
	var m models.OrganizationMembership
	if err := r.db.Where("user_id = ?", userID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *OrganizationRepository) ListMembers(organizationID uint) ([]models.OrganizationMembership, error) {
	var members []models.OrganizationMembership
	if err := r.db.Where("organization_id = ?", organizationID).Order("id ASC").Find(&members).Error; err != nil {
		return nil, err
	}
	return members, nil
}

// GetUserOrganizationID は users.organization_id を返す。
func (r *OrganizationRepository) GetUserOrganizationID(userID uint) (uint, error) {
	var orgID uint
	err := r.db.Model(&models.User{}).Select("organization_id").Where("id = ?", userID).Scan(&orgID).Error
	if err != nil {
		return 0, err
	}
	if orgID == 0 {
		return models.DefaultOrganizationID, nil
	}
	return orgID, nil
}

// IsUserAdmin は users.is_admin を返す(プラットフォーム管理者はテナント制約を受けない)。
func (r *OrganizationRepository) IsUserAdmin(userID uint) (bool, error) {
	var isAdmin bool
	err := r.db.Model(&models.User{}).Select("is_admin").Where("id = ?", userID).Scan(&isAdmin).Error
	if err != nil {
		return false, err
	}
	return isAdmin, nil
}

// SetUserOrganizationID はユーザーの所属組織を更新する。
func (r *OrganizationRepository) SetUserOrganizationID(userID, organizationID uint) error {
	return r.db.Model(&models.User{}).Where("id = ?", userID).Update("organization_id", organizationID).Error
}

// FindUserInOrganization は同一組織のユーザーのみ返す（クロステナント遮断用）。
func (r *OrganizationRepository) FindUserInOrganization(organizationID, userID uint) (*models.User, error) {
	var user models.User
	if err := r.db.Where("id = ? AND organization_id = ?", userID, organizationID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

// FindChatMessageInOrganization は組織スコープ付きでチャットメッセージを取得する。
func (r *OrganizationRepository) FindChatMessageInOrganization(organizationID, messageID uint) (*models.ChatMessage, error) {
	var msg models.ChatMessage
	if err := r.db.Where("id = ? AND organization_id = ?", messageID, organizationID).First(&msg).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &msg, nil
}

// FindInterviewSessionInOrganization は組織スコープ付きで面接セッションを取得する。
func (r *OrganizationRepository) FindInterviewSessionInOrganization(organizationID, sessionID uint) (*models.InterviewSession, error) {
	var session models.InterviewSession
	if err := r.db.Where("id = ? AND organization_id = ?", sessionID, organizationID).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &session, nil
}

// FindResumeDocumentInOrganization は組織スコープ付きで履歴書ドキュメントを取得する。
func (r *OrganizationRepository) FindResumeDocumentInOrganization(organizationID, documentID uint) (*models.ResumeDocument, error) {
	var doc models.ResumeDocument
	if err := r.db.Where("id = ? AND organization_id = ?", documentID, organizationID).First(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &doc, nil
}

func NormalizeOrgSlug(slug string) string {
	slug = strings.ToLower(strings.TrimSpace(slug))
	slug = strings.ReplaceAll(slug, " ", "-")
	return slug
}

// AddMemberTransactional はメンバー追加と users / 関連行の organization_id 更新を同一 TX で行う。
func (r *OrganizationRepository) AddMemberTransactional(m *models.OrganizationMembership) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.User{}).Where("id = ?", m.UserID).
			Update("organization_id", m.OrganizationID).Error; err != nil {
			return err
		}
		return reassignUserScopedOrganizationID(tx, m.UserID, m.OrganizationID)
	})
}

// RemoveMemberTransactional はメンバー削除と users.organization_id のデフォルト復帰を同一 TX で行う。
func (r *OrganizationRepository) RemoveMemberTransactional(organizationID, userID uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("organization_id = ? AND user_id = ?", organizationID, userID).
			Delete(&models.OrganizationMembership{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(&models.User{}).Where("id = ?", userID).
			Update("organization_id", models.DefaultOrganizationID).Error; err != nil {
			return err
		}
		return reassignUserScopedOrganizationID(tx, userID, models.DefaultOrganizationID)
	})
}

// MoveUserFromDefault は既定組織にいる利用者（システム管理者を除く）を学園 organizationID へ移す（SOCAIAGENT-988）。
// users・organization_memberships・利用者のデータ・費用の明細（api_call_logs）の organization_id と、学校（schoolID。nil は未設定）を
// 1つのトランザクションで付け替える。既定組織にいない・システム管理者なら何もせず false を返す。
func (r *OrganizationRepository) MoveUserFromDefault(ctx context.Context, userID, organizationID uint, schoolID *uint) (bool, error) {
	moved := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.User{}).
			Where("id = ? AND organization_id = ? AND is_admin = ?", userID, models.DefaultOrganizationID, false).
			Updates(map[string]any{"organization_id": organizationID, "school_id": schoolID})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		if err := tx.Model(&models.OrganizationMembership{}).Where("user_id = ?", userID).
			Update("organization_id", organizationID).Error; err != nil {
			return err
		}
		moved = true
		if err := reassignUserScopedOrganizationID(tx, userID, organizationID); err != nil {
			return err
		}
		// 費用の明細も学園へ付け替える（ユーザーの判断・案B）。api_call_log_daily は24ヶ月より古い明細を畳んで
		// 明細を消した合計で、利用者の ID を持たないので、畳んだ分は付け替えられず元の組織に残る（作り直す日次は無い）。
		// 残っている明細は行ロックを取って付け替えるので、日次へ畳む定期処理（RollupBatch）と同時に走っても、
		// 1行は「明細のまま移る」か「先に畳まれて元の組織の日次に入る」のどちらか一方になり、二重に数えない。
		return tx.Model(&models.APICallLog{}).Where("user_id = ?", userID).
			Update("organization_id", organizationID).Error
	})
	if err != nil {
		return false, err
	}
	return moved, nil
}

// ListBindableDefaultUsers は既定組織にいる、メール確認済みの利用者を返す（SOCAIAGENT-988）。
// 確認済みは、パスワードの利用者なら email_verified_at、Google の利用者なら作成時に Google が確認している。
// GitHub の利用者は作成時のメールが未確認のことがあるので、email_verified_at が無ければ除く（次のログインで判定する）。
func (r *OrganizationRepository) ListBindableDefaultUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := r.db.WithContext(ctx).
		Select("id", "email", "school_name", "school_id", "organization_id", "is_admin", "email_verified_at", "oauth_provider").
		Where("organization_id = ? AND is_admin = ? AND is_guest = ? AND withdrawn_at IS NULL", models.DefaultOrganizationID, false, false).
		Where("email_verified_at IS NOT NULL OR oauth_provider = ?", "google").
		Order("id ASC").Find(&users).Error
	return users, err
}

// CountUserScopedRows は、既定組織からの移し替えで付け替える行の件数を表ごとに返す（SOCAIAGENT-988）。
// 一括の移し替えの dry-run で出す。表は MoveUserFromDefault が付け替えるものと同じ（費用の明細を含む）。
// ponytail: 利用者1人ごとに表の数だけ数える。一回きりのコマンドで、対象が数千人までなら十分。
func (r *OrganizationRepository) CountUserScopedRows(ctx context.Context, userID uint) (map[string]int64, error) {
	db := r.db.WithContext(ctx)
	out := map[string]int64{}
	for _, t := range userScopedTables {
		var n int64
		if err := db.Model(t.model).Where("user_id = ?", userID).Count(&n).Error; err != nil {
			return nil, err
		}
		out[t.name] = n
	}
	// 本選考の面接（SOCAIAGENT-911）は user_id を持たないので、移し替えと同じく応募経由で数える
	var si int64
	if err := db.Model(&models.SelectionInterview{}).
		Where("application_id IN (?)", db.Model(&models.UserApplicationStatus{}).Select("id").Where("user_id = ?", userID)).
		Count(&si).Error; err != nil {
		return nil, err
	}
	out["selection_interviews"] = si
	var n int64
	if err := db.Model(&models.APICallLog{}).Where("user_id = ?", userID).Count(&n).Error; err != nil {
		return nil, err
	}
	out[apiCallLogsTable] = n
	return out, nil
}

// userScopedTables は、利用者が学園を移るときに organization_id を付け替える利用者のデータの表。
var userScopedTables = []struct {
	name  string
	model any
}{
	{"chat_messages", &models.ChatMessage{}},
	{"user_weight_scores", &models.UserWeightScore{}},
	{"interview_sessions", &models.InterviewSession{}},
	{"interview_videos", &models.InterviewVideo{}},
	{"resume_documents", &models.ResumeDocument{}},
	// ES の添削も学園の先生が見るので移す（SOCAIAGENT-988）
	{"es_reviews", &models.ESReview{}},
}

// apiCallLogsTable は費用の明細。既定組織からの移し替え（MoveUserFromDefault）でだけ付け替える。
const apiCallLogsTable = "api_call_logs"

func reassignUserScopedOrganizationID(tx *gorm.DB, userID, organizationID uint) error {
	for _, t := range userScopedTables {
		if err := tx.Model(t.model).Where("user_id = ?", userID).
			Update("organization_id", organizationID).Error; err != nil {
			return err
		}
	}
	// 本選考の面接（SOCAIAGENT-911）は user_id を持たないので、応募経由で付け替える。
	return tx.Model(&models.SelectionInterview{}).
		Where("application_id IN (?)", tx.Model(&models.UserApplicationStatus{}).Select("id").Where("user_id = ?", userID)).
		Update("organization_id", organizationID).Error
}
