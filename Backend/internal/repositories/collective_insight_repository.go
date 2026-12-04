package repositories

import (
	"Backend/internal/models"
	"encoding/json"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CollectiveInsightRepository struct {
	db *gorm.DB
}

func NewCollectiveInsightRepository(db *gorm.DB) *CollectiveInsightRepository {
	return &CollectiveInsightRepository{db: db}
}

// LogAction 行動ログを保存する（同意済みユーザーのみ）
// viewed 以外は (anonymous_user_id, company_id, action_type) が一意。同時送信で後から来た側が
// 一意制約に当たっても、記録済みと同じ意味なので成功として扱う。
func (r *CollectiveInsightRepository) LogAction(log *models.CollectiveInsightLog) error {
	if err := r.db.Create(log).Error; err != nil && !isDuplicateEntryErr(err) {
		return err
	}
	return nil
}

// HasAction は、同じ匿名ユーザーが同じ企業に対して同じ種別の行動をすでに記録しているかを返す。
// 通過率（passed / applied）が 100% を超えないよう、1人1企業1種別につき1行にするために使う。
func (r *CollectiveInsightRepository) HasAction(anonymousUserID string, companyID uint, actionType string) (bool, error) {
	var n int64
	err := r.db.Model(&models.CollectiveInsightLog{}).
		Where("anonymous_user_id = ? AND company_id = ? AND action_type = ?", anonymousUserID, companyID, actionType).
		Limit(1).Count(&n).Error
	return n > 0, err
}

// IsConsentGiven ユーザーが集合知参加に同意しているか確認する
func (r *CollectiveInsightRepository) IsConsentGiven(userID uint) (bool, error) {
	var user models.User
	err := r.db.Select("allow_collective_insight").First(&user, userID).Error
	if err != nil {
		return false, err
	}
	return user.AllowCollectiveInsight, nil
}

// UpdateConsent ユーザーの同意設定を更新する
func (r *CollectiveInsightRepository) UpdateConsent(userID uint, allow bool) error {
	return r.db.Model(&models.User{}).
		Where("id = ?", userID).
		Update("allow_collective_insight", allow).Error
}

// SimilarUserPassedCompaniesRow 類似ユーザーの通過企業行
type SimilarUserPassedCompaniesRow struct {
	CompanyID       uint
	CompanyName     string
	PassCount       int
	AvgPasserScores string // JSON
	CollectiveScore float64
}

// GetPassedCompaniesBySimilarUsers 類似スコアプロファイルのユーザーが通過した企業を返す
// similarUserHashes: 類似ユーザーの匿名ID一覧
func (r *CollectiveInsightRepository) GetPassedCompaniesBySimilarUsers(
	similarUserHashes []string,
	excludeCompanyIDs []uint,
) ([]SimilarUserPassedCompaniesRow, error) {
	if len(similarUserHashes) == 0 {
		return nil, nil
	}

	// 除外する企業があるときだけ NOT IN を足す。SQL本体を二重に持たない。
	excludeClause := ""
	args := []any{len(similarUserHashes), similarUserHashes}
	if len(excludeCompanyIDs) > 0 {
		excludeClause = "AND cil.company_id NOT IN ?"
		args = append(args, excludeCompanyIDs)
	}

	rows := []SimilarUserPassedCompaniesRow{}
	query := r.db.Raw(`
		SELECT
			cil.company_id,
			c.name AS company_name,
			COUNT(*) AS pass_count,
			'' AS avg_passer_scores,
			CAST(COUNT(*) AS FLOAT) / ? AS collective_score
		FROM collective_insight_logs cil
		INNER JOIN companies c ON c.id = cil.company_id
		WHERE cil.anonymous_user_id IN ?
		  AND cil.action_type IN ('passed', 'applied')
		  `+excludeClause+`
		GROUP BY cil.company_id, c.name
		ORDER BY pass_count DESC
		LIMIT 20
	`, args...)

	err := query.Scan(&rows).Error
	return rows, err
}

// GetUserScoreSnapshots 類似ユーザー検索のためにスコアスナップショットを取得する
// action_type = 'applied' のログからスコア分布を集める
func (r *CollectiveInsightRepository) GetUserScoreSnapshots(limit int) ([]models.CollectiveInsightLog, error) {
	var logs []models.CollectiveInsightLog
	err := r.db.Where("action_type = ? AND score_snapshot != ''", "applied").
		Order("created_at DESC").
		Limit(limit).
		Find(&logs).Error
	return logs, err
}

// UpsertBehaviorSummary 企業別行動サマリーを更新する
func (r *CollectiveInsightRepository) UpsertBehaviorSummary(summary *models.AnonymizedBehaviorSummary) error {
	return r.db.Save(summary).Error
}

// GetTopPassRateCompanies 通過率上位の企業サマリーを返す
func (r *CollectiveInsightRepository) GetTopPassRateCompanies(limit int) ([]models.AnonymizedBehaviorSummary, error) {
	var summaries []models.AnonymizedBehaviorSummary
	err := r.db.Where("apply_count >= 3").
		Order("pass_rate DESC, company_id ASC"). // 同率の企業の並びを固定する（SOCAIAGENT-781）
		Limit(limit).
		Find(&summaries).Error
	return summaries, err
}

// RebuildSummaries 全企業の行動サマリーを再集計する（バッチ用）
// N+1を回避するため、全企業のアクション集計・通過スコアを2クエリで一括取得し
// 一括 upsert（INSERT ON DUPLICATE KEY UPDATE）で書き込む
func (r *CollectiveInsightRepository) RebuildSummaries() error {
	type rawSummary struct {
		CompanyID  uint
		ViewCount  int
		ApplyCount int
		PassCount  int
	}

	// クエリ1: 企業ごとのアクション集計
	var raws []rawSummary
	if err := r.db.Raw(`
		SELECT
			company_id,
			SUM(CASE WHEN action_type = 'viewed' THEN 1 ELSE 0 END) AS view_count,
			SUM(CASE WHEN action_type = 'applied' THEN 1 ELSE 0 END) AS apply_count,
			SUM(CASE WHEN action_type = 'passed' THEN 1 ELSE 0 END) AS pass_count
		FROM collective_insight_logs
		GROUP BY company_id
	`).Scan(&raws).Error; err != nil {
		return err
	}
	if len(raws) == 0 {
		return nil
	}

	// クエリ2: 通過ユーザーのスコアスナップショットを一括取得してメモリ内で集計
	var passedLogs []models.CollectiveInsightLog
	if err := r.db.Select("company_id, score_snapshot").
		Where("action_type = 'passed' AND score_snapshot != ''").
		Find(&passedLogs).Error; err != nil {
		return err
	}

	// 企業ごとにスコアを集計（メモリ内）
	sumsByCompany := make(map[uint]map[string]float64, len(passedLogs))
	countsByCompany := make(map[uint]map[string]int, len(passedLogs))
	for _, log := range passedLogs {
		var scores map[string]float64
		if err := json.Unmarshal([]byte(log.ScoreSnapshot), &scores); err != nil {
			continue
		}
		if sumsByCompany[log.CompanyID] == nil {
			sumsByCompany[log.CompanyID] = make(map[string]float64)
			countsByCompany[log.CompanyID] = make(map[string]int)
		}
		for cat, score := range scores {
			sumsByCompany[log.CompanyID][cat] += score
			countsByCompany[log.CompanyID][cat]++
		}
	}

	// 書き込みスライスを構築
	summaries := make([]models.AnonymizedBehaviorSummary, 0, len(raws))
	for _, raw := range raws {
		passRate := 0.0
		if raw.ApplyCount > 0 {
			passRate = float64(raw.PassCount) / float64(raw.ApplyCount) * 100
		}

		avgScores := make(map[string]float64)
		if sums, ok := sumsByCompany[raw.CompanyID]; ok {
			counts := countsByCompany[raw.CompanyID]
			for cat, sum := range sums {
				avgScores[cat] = sum / float64(counts[cat])
			}
		}
		avgJSON, _ := json.Marshal(avgScores)

		summaries = append(summaries, models.AnonymizedBehaviorSummary{
			CompanyID:       raw.CompanyID,
			ViewCount:       raw.ViewCount,
			ApplyCount:      raw.ApplyCount,
			PassCount:       raw.PassCount,
			PassRate:        passRate,
			AvgPasserScores: string(avgJSON),
		})
	}

	// クエリ3: 一括 upsert（company_id の uniqueIndex を利用）
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "company_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"view_count", "apply_count", "pass_count", "pass_rate", "avg_passer_scores", "updated_at",
		}),
	}).CreateInBatches(summaries, 100).Error
}
