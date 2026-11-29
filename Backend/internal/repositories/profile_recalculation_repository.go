package repositories

import (
	"Backend/domain/valueobject"
	"Backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ProfileRecalculationRepository 企業プロファイル再計算用リポジトリ
type ProfileRecalculationRepository struct {
	db *gorm.DB
}

func NewProfileRecalculationRepository(db *gorm.DB) *ProfileRecalculationRepository {
	return &ProfileRecalculationRepository{db: db}
}

// PassedApplicantScores 通過実績の集計結果。
// Averages は「実測があった軸」だけを持つ。未計測の軸はキー自体を入れない。
type PassedApplicantScores struct {
	CompanyID   uint
	SampleCount int
	Averages    map[string]float64
}

// GetPassedApplicantScores 企業ごとの通過実績スコアを集計する。
//
// マッチ度（user_company_matches.*_match）ではなく、通過者の学生スコアを使う。
// 応募時点の score_snapshot.categories を優先し、無い場合だけ診断セッションの
// user_weight_scores に倒す。軸ごとに実測があった応募だけを平均し、未計測を 0 扱いしない。
func (r *ProfileRecalculationRepository) GetPassedApplicantScores(companyID uint) (*PassedApplicantScores, error) {
	type appRow struct {
		ID            uint
		UserID        uint
		SessionID     string
		ScoreSnapshot string
	}
	var apps []appRow
	err := r.db.Table("user_application_statuses uas").
		Select("uas.id, uas.user_id, COALESCE(ucm.session_id, '') AS session_id, COALESCE(uas.score_snapshot, '') AS score_snapshot").
		Joins("LEFT JOIN user_company_matches ucm ON ucm.id = uas.match_id").
		Where("uas.company_id = ? AND uas.status IN ?", companyID, models.FlywheelPassedStatusFilter()).
		Scan(&apps).Error
	if err != nil {
		return nil, fmt.Errorf("集計クエリエラー: %w", err)
	}

	out := &PassedApplicantScores{
		CompanyID:   companyID,
		SampleCount: len(apps),
		Averages:    map[string]float64{},
	}
	if len(apps) == 0 {
		return out, nil
	}

	type agg struct {
		sum float64
		n   int
	}
	byCat := map[string]*agg{}
	for _, app := range apps {
		scores, ok := applicantScoresForRecalc(app.ScoreSnapshot)
		if !ok {
			// GetPassedApplicantScores 自体は未移行の allowlist メソッドなので Background。
			scores, err = r.loadUserWeightScores(context.Background(), app.UserID, app.SessionID)
			if err != nil {
				return nil, err
			}
		}
		for cat, score := range scores {
			a := byCat[cat]
			if a == nil {
				a = &agg{}
				byCat[cat] = a
			}
			a.sum += score
			a.n++
		}
	}
	for cat, a := range byCat {
		if a.n == 0 {
			continue
		}
		out.Averages[cat] = a.sum / float64(a.n)
	}
	return out, nil
}

func applicantScoresForRecalc(raw string) (map[string]float64, bool) {
	snap, ok := parseScoreSnapshot(raw)
	if !ok {
		return nil, false
	}
	filtered := filterCanonicalMeasuredScores(snap)
	return filtered, len(filtered) > 0
}

func filterCanonicalMeasuredScores(in map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for _, cat := range valueobject.AllWeightCategories() {
		key := string(cat)
		score, ok := in[key]
		if !ok {
			continue
		}
		// 0 は未評価の初期値として扱う。診断が進んでいない軸を重視度 0 に落とさない。
		if score == 0 {
			continue
		}
		out[key] = score
	}
	return out
}

func (r *ProfileRecalculationRepository) loadUserWeightScores(ctx context.Context, userID uint, sessionID string) (map[string]float64, error) {
	if userID == 0 || sessionID == "" {
		return map[string]float64{}, nil
	}
	var rows []models.UserWeightScore
	err := r.db.WithContext(ctx).Where("user_id = ? AND session_id = ? AND score <> 0", userID, sessionID).
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("学生スコア取得エラー: %w", err)
	}
	out := map[string]float64{}
	for _, row := range rows {
		if row.Score == 0 {
			continue
		}
		normalized, err := valueobject.ParseWeightCategory(row.WeightCategory)
		if err != nil {
			continue
		}
		out[string(normalized)] = row.Score
	}
	return out, nil
}

// GetAllCompanyIDsWithPassedApplicants 通過実績がある企業IDを全件取得
func (r *ProfileRecalculationRepository) GetAllCompanyIDsWithPassedApplicants() ([]uint, error) {
	var ids []uint
	err := r.db.Table("user_application_statuses").
		Select("DISTINCT company_id").
		Where("status IN ?", models.FlywheelPassedStatusFilter()).
		Pluck("company_id", &ids).Error
	return ids, err
}

// SaveHistory プロファイル更新前後の履歴を保存
func (r *ProfileRecalculationRepository) SaveHistory(
	companyID uint,
	prev, next *models.CompanyWeightProfile,
	trigger string,
	sampleCount int,
) error {
	prevJSON, err := json.Marshal(prev)
	if err != nil {
		return err
	}
	nextJSON, err := json.Marshal(next)
	if err != nil {
		return err
	}
	h := &models.CompanyProfileUpdateHistory{
		CompanyID:       companyID,
		PreviousProfile: string(prevJSON),
		NewProfile:      string(nextJSON),
		Trigger:         trigger,
		SampleCount:     sampleCount,
		CreatedAt:       time.Now(),
	}
	return r.db.Create(h).Error
}

// GetLatestHistory 企業の最新の更新履歴を取得（ロールバック用）
func (r *ProfileRecalculationRepository) GetLatestHistory(companyID uint) (*models.CompanyProfileUpdateHistory, error) {
	var h models.CompanyProfileUpdateHistory
	err := r.db.Where("company_id = ?", companyID).
		Order("created_at DESC").
		First(&h).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &h, err
}

// ListHistory 企業の更新履歴一覧を取得
func (r *ProfileRecalculationRepository) ListHistory(companyID uint, limit int) ([]*models.CompanyProfileUpdateHistory, error) {
	var hs []*models.CompanyProfileUpdateHistory
	err := r.db.Where("company_id = ?", companyID).
		Order("created_at DESC").
		Limit(limit).
		Find(&hs).Error
	return hs, err
}
