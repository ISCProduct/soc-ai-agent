package repositories

import (
	"Backend/internal/matchrank"
	"Backend/internal/models"
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserCompanyMatchRepository struct {
	db *gorm.DB
}

func NewUserCompanyMatchRepository(db *gorm.DB) *UserCompanyMatchRepository {
	return &UserCompanyMatchRepository{db: db}
}

// upsertAssignments は衝突時に上書きする列（ON DUPLICATE KEY UPDATE の右辺）。
// is_viewed / is_favorited / is_applied はユーザー操作の結果なので含めない（再計算で消さない）。
var upsertAssignments = clause.AssignmentColumns([]string{
	"job_position_id",
	"match_score",
	"technical_match",
	"teamwork_match",
	"leadership_match",
	"creativity_match",
	"stability_match",
	"growth_match",
	"work_life_match",
	"challenge_match",
	"detail_match",
	"communication_match",
	"matched_axis_count",
	"fit_mismatch_axes",
	"job_matched",
	"preference_tier",
	"preference_checks",
	"preference_basis",
	"match_reason",
	// 理由と一緒に更新する。AI理由を作らない再計算では空になり、
	// 存在しないAI理由を古い版が生成したことにならない。
	"match_reason_prompt_version",
	"updated_at",
})

// CreateOrUpdate マッチング結果を作成または更新（1社だけ。ほかの企業の段は触らない）
func (r *UserCompanyMatchRepository) CreateOrUpdate(match *models.UserCompanyMatch) error {
	if match == nil {
		return nil
	}
	_, err := upsertMatches(r.db, match.UserID, match.SessionID, []*models.UserCompanyMatch{match})
	return err
}

// CreateOrUpdateBatch はセッションの再計算結果を保存する。
//
// 渡さなかった企業（プロファイルが無い・未検証で今回は計算しなかった企業）の行は消さないが、
// 希望の段（preference_tier / preference_checks / preference_basis）だけは 0 に戻す（SOCAIAGENT-850）。古い段が残ると、
// 段で並べない再計算（希望なし・cmd/amplify-profiles）でも推薦一覧の上に残り続ける。
// 閲覧・お気に入り・応募のフラグと更新時刻は触らない。
func (r *UserCompanyMatchRepository) CreateOrUpdateBatch(userID uint, sessionID string, matches []*models.UserCompanyMatch) (int, error) {
	// upsert と段のリセットは一緒に反映する（片方だけ残ると、新しいスコアに古い段が混ざる）。
	// 計算対象が0社でもリセットは行う（全社が対象外になったセッションの段を残さない）。
	var n int
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var err error
		if n, err = upsertMatches(tx, userID, sessionID, matches); err != nil {
			return err
		}
		companyIDs := make([]uint, 0, len(matches))
		for _, x := range matches {
			if x != nil && x.UserID == userID && x.SessionID == sessionID {
				companyIDs = append(companyIDs, x.CompanyID)
			}
		}
		q := tx.Model(&models.UserCompanyMatch{}).
			Where("user_id = ? AND session_id = ? AND preference_tier <> 0", userID, sessionID)
		if len(companyIDs) > 0 {
			q = q.Where("company_id NOT IN ?", companyIDs)
		}
		if err := q.UpdateColumns(map[string]any{"preference_tier": 0, "preference_checks": "", "preference_basis": ""}).Error; err != nil {
			return fmt.Errorf("reset stale preference tiers: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// upsertMatches は同一 user/session のマッチを一括 upsert する。
//
// 一意キー uniq_user_session_company で衝突を検出し、1回の INSERT ... ON DUPLICATE KEY UPDATE
// で作成と更新をまとめる（#1166）。既存の閲覧/お気に入り/応募フラグは upsertAssignments に
// 含めないことで保持される。保存に失敗した場合はエラーを呼び出し元へ返す。
func upsertMatches(db *gorm.DB, userID uint, sessionID string, matches []*models.UserCompanyMatch) (int, error) {
	if len(matches) == 0 {
		return 0, nil
	}

	rows := make([]*models.UserCompanyMatch, 0, len(matches))
	for _, match := range matches {
		if match == nil || match.UserID != userID || match.SessionID != sessionID {
			continue
		}
		// 呼び出し元の値を書き換えないよう、写しの主キーを空にする
		// (既存行のIDは分からないので、衝突検出は一意キーに任せる)
		m := *match
		m.ID = 0
		rows = append(rows, &m)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	// MySQL ドライバは OnConflict.Columns を無視して ON DUPLICATE KEY UPDATE を書くだけなので
	// 衝突検出は一意キー uniq_user_session_company（migration 000023）に依存する。
	// 将来この表に別の一意キーを足すと、そちらでも衝突して同じ列が更新される点に注意。
	// Company/User/JobPosition は関連の書き込みを避けるため、保存対象から外す。
	err := db.Omit(clause.Associations).
		Clauses(clause.OnConflict{DoUpdates: upsertAssignments}).
		CreateInBatches(rows, 100).Error
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// CompanyHasWeightProfileSQL は「会社単位プロファイルを持つ企業」に限定する SQL 条件を返す（#1380）。
//
// プロファイルが無い企業は CalculateMatching が計算対象から外す（matching_service.go）。
// だが既に保存済みの user_company_matches は残るため、読み出し側でも外さないと
// デプロイ前にデフォルト重み（全軸50）で作られた行や、プロファイル削除前に作られた行が
// 推薦一覧・メールレポート・教員の低マッチ集計に古いスコアのまま出続ける。
//
// 行は消さない。is_viewed / is_favorited / is_applied はユーザー操作の結果で、
// プロファイル生成をやり直せばそのまま復帰できる。削除すると復帰できない。
//
// companyIDColumn は呼び出し元がコード内リテラルで渡す列名（外部入力を渡さないこと）。
// テーブル名つきで渡すこと。無修飾の "company_id" は内側の cwp.company_id に解決され、
// 対象企業と結びつかない（どこかの企業にプロファイルがあれば常に真になる）。
func CompanyHasWeightProfileSQL(companyIDColumn string) string {
	return "EXISTS (SELECT 1 FROM company_weight_profiles cwp" +
		" WHERE cwp.company_id = " + companyIDColumn +
		" AND cwp.job_position_id IS NULL)"
}

// PublishedCompanySQL は掲載承認済みで有効な企業に限定する SQL 条件を返す。
//
// CalculateMatching は公開企業だけを計算対象にするが、保存済みの user_company_matches は残る。
// ここで外さないと、非公開に戻した企業が古い適合度のまま推薦やお気に入り一覧へ出続ける。
func PublishedCompanySQL(companyIDColumn string) string {
	return "EXISTS (SELECT 1 FROM companies c" +
		" WHERE c.id = " + companyIDColumn +
		" AND c.is_active = true" +
		" AND c.data_status = 'published'" +
		" AND c.deleted_at IS NULL)"
}

// FindTopMatchesByUserAndSession は推薦一覧の並び（希望の段 → 志向の近さ。matchrank.Order）で企業を取得する。
func (r *UserCompanyMatchRepository) FindTopMatchesByUserAndSession(
	userID uint, sessionID string, limit int,
) ([]*models.UserCompanyMatch, error) {
	return r.findTopMatches(context.Background(), userID, sessionID, limit, matchrank.Order())
}

// FindTopMatchesByScore は希望の段を入れない志向の近さの順で企業を取得する（SOCAIAGENT-850）。
// 推薦一覧以外で上位N社を読むところ（品質チェック・分析・メールのレポート）はこちらを使う。
func (r *UserCompanyMatchRepository) FindTopMatchesByScore(
	ctx context.Context, userID uint, sessionID string, limit int,
) ([]*models.UserCompanyMatch, error) {
	return r.findTopMatches(ctx, userID, sessionID, limit, matchrank.LegacyOrderSQL)
}

func (r *UserCompanyMatchRepository) findTopMatches(
	ctx context.Context, userID uint, sessionID string, limit int, order string,
) ([]*models.UserCompanyMatch, error) {
	var ms []*models.UserCompanyMatch
	q := r.db.WithContext(ctx).Where("user_id = ? AND session_id = ?", userID, sessionID).
		Where(CompanyHasWeightProfileSQL("user_company_matches.company_id"))
	if gate := registryGateExistsSQL("user_company_matches.company_id"); gate != "" {
		// 登記照合のゲート（SOCAIAGENT-617）。ゲートを有効にする前に作られたマッチも出さない
		q = q.Where(gate)
	}
	err := q.Where(PublishedCompanySQL("user_company_matches.company_id")).
		Order(order).
		Limit(limit).
		Preload("Company").
		Preload("JobPosition").
		Find(&ms).Error

	if err != nil {
		return nil, err
	}

	return ms, nil
}

// FindFavoritedByUser はお気に入りを企業ごとに1行へまとめて返す。
//
// 代表行は診断の新しさ（その診断のマッチが作られた created_at）で選ぶ。
// updated_at は再計算・閲覧・応募・解除でも進むので、古い診断が新しい診断より
// 新しく見える。先に1社へまとめてから件数を切る。更新が新しい順に1000行で
// 切ると、適合度が上位の企業が窓の外に落ちる。
// プロファイルの無い企業はここで外す。後段で落とすと件数を食ったまま画面に出ず、
// 学生から外せなくなる。
func (r *UserCompanyMatchRepository) FindFavoritedByUser(ctx context.Context, userID uint) ([]*models.UserCompanyMatch, error) {
	var picked []struct {
		ID uint
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT id FROM (
  SELECT id,
         ROW_NUMBER() OVER (
           PARTITION BY company_id
           ORDER BY created_at DESC, id DESC
         ) AS rn
  FROM user_company_matches
  WHERE user_id = ? AND is_favorited = ? AND `+CompanyHasWeightProfileSQL("user_company_matches.company_id")+
		registryGateExistsAndSQL("user_company_matches.company_id")+`
    AND `+PublishedCompanySQL("user_company_matches.company_id")+`
) ranked
WHERE rn = 1`, userID, true).Scan(&picked).Error
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return []*models.UserCompanyMatch{}, nil
	}
	ids := make([]uint, len(picked))
	for i, row := range picked {
		ids[i] = row.ID
	}

	var ms []*models.UserCompanyMatch
	err = r.db.WithContext(ctx).Where("id IN ?", ids).
		Preload("Company").
		Preload("JobPosition").
		Find(&ms).Error
	if err != nil {
		return nil, err
	}
	return ms, nil
}

// UnfavoriteCompany はそのユーザーの、その企業のお気に入りをすべて外す。
func (r *UserCompanyMatchRepository) UnfavoriteCompany(ctx context.Context, userID uint, companyID uint) error {
	return r.db.WithContext(ctx).Model(&models.UserCompanyMatch{}).
		Where("user_id = ? AND company_id = ? AND is_favorited = ?", userID, companyID, true).
		Update("is_favorited", false).Error
}

// FindByID IDでマッチング結果を取得
func (r *UserCompanyMatchRepository) FindByID(id uint) (*models.UserCompanyMatch, error) {
	var m models.UserCompanyMatch
	err := r.db.Preload("Company").
		Preload("JobPosition").
		First(&m, id).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MarkAsViewed 閲覧済みにする
func (r *UserCompanyMatchRepository) MarkAsViewed(matchID uint) error {
	return r.db.Model(&models.UserCompanyMatch{}).
		Where("id = ?", matchID).
		Update("is_viewed", true).Error
}

// ToggleFavorite お気に入りをトグル
func (r *UserCompanyMatchRepository) ToggleFavorite(matchID uint) error {
	var match models.UserCompanyMatch
	if err := r.db.First(&match, matchID).Error; err != nil {
		return err
	}
	return r.db.Model(&match).Update("is_favorited", !match.IsFavorited).Error
}

// SetFavorite お気に入りを指定値にする（読まずに書くので冪等。SOCAIAGENT-1074）
func (r *UserCompanyMatchRepository) SetFavorite(ctx context.Context, matchID uint, favorited bool) error {
	return r.db.WithContext(ctx).Model(&models.UserCompanyMatch{}).
		Where("id = ?", matchID).
		Update("is_favorited", favorited).Error
}

// MarkAsApplied 応募済みにする
func (r *UserCompanyMatchRepository) MarkAsApplied(matchID uint) error {
	return r.db.Model(&models.UserCompanyMatch{}).
		Where("id = ?", matchID).
		Update("is_applied", true).Error
}

// GetMatchStatistics マッチング統計情報を取得する。
// 件数と平均は1回の SELECT にまとめ、失敗した集計を 0 として返さない（SOCAIAGENT-517）。
func (r *UserCompanyMatchRepository) GetMatchStatistics(userID uint, sessionID string) (map[string]any, error) {
	var result struct {
		TotalMatches   int64
		ViewedCount    int64
		FavoritedCount int64
		AppliedCount   int64
		AvgMatchScore  float64
	}

	err := r.db.Model(&models.UserCompanyMatch{}).
		Select(`COUNT(*) AS total_matches,
			COALESCE(SUM(CASE WHEN is_viewed = 1 THEN 1 ELSE 0 END), 0) AS viewed_count,
			COALESCE(SUM(CASE WHEN is_favorited = 1 THEN 1 ELSE 0 END), 0) AS favorited_count,
			COALESCE(SUM(CASE WHEN is_applied = 1 THEN 1 ELSE 0 END), 0) AS applied_count,
			COALESCE(AVG(match_score), 0) AS avg_match_score`).
		Where("user_id = ? AND session_id = ?", userID, sessionID).
		Scan(&result).Error
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"total_matches":   result.TotalMatches,
		"viewed_count":    result.ViewedCount,
		"favorited_count": result.FavoritedCount,
		"applied_count":   result.AppliedCount,
		"avg_match_score": result.AvgMatchScore,
	}, nil
}
