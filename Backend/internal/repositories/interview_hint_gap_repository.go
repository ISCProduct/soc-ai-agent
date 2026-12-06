package repositories

import (
	"context"
	"time"
	"unicode/utf8"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// InterviewHintGapRepository は面接傾向を出せなかった企業（interview_hint_gaps）の永続化。
type InterviewHintGapRepository struct {
	db *gorm.DB
}

func NewInterviewHintGapRepository(db *gorm.DB) *InterviewHintGapRepository {
	return &InterviewHintGapRepository{db: db}
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Record は面接傾向を出せなかったことを記録する。同じ企業名は1行にまとめて回数を足し、
// 対応済みにしたものでも再び起きたら一覧へ戻す（resolved_at を空にする）。
func (r *InterviewHintGapRepository) Record(ctx context.Context, companyName string, companyID *uint, position string, at time.Time) error {
	return r.db.WithContext(ctx).Exec(
		`INSERT INTO interview_hint_gaps (company_name, company_id, position, miss_count, first_seen_at, last_seen_at)
		 VALUES (?, ?, ?, 1, ?, ?)
		 ON DUPLICATE KEY UPDATE
		   miss_count = miss_count + 1,
		   company_id = COALESCE(VALUES(company_id), company_id),
		   position = VALUES(position),
		   last_seen_at = VALUES(last_seen_at),
		   resolved_at = NULL`,
		truncateRunes(companyName, 191), companyID, truncateRunes(position, 100), at, at,
	).Error
}

// ResolveByName は、その企業の面接傾向を出せるようになったときに一覧から外す。
func (r *InterviewHintGapRepository) ResolveByName(ctx context.Context, companyName string, at time.Time) error {
	return r.db.WithContext(ctx).Model(&models.InterviewHintGap{}).
		Where("company_name = ? AND resolved_at IS NULL", truncateRunes(companyName, 191)).
		Update("resolved_at", at).Error
}

// Resolve は管理者が対応済みにした行を一覧から外す。対象が無ければ false。
func (r *InterviewHintGapRepository) Resolve(ctx context.Context, id uint, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.InterviewHintGap{}).
		Where("id = ? AND resolved_at IS NULL", id).
		Update("resolved_at", at)
	return res.RowsAffected > 0, res.Error
}

// ListOpen は未対応のものを、最後に起きた順に最大 limit 件返す。
func (r *InterviewHintGapRepository) ListOpen(ctx context.Context, limit int) ([]models.InterviewHintGap, error) {
	var out []models.InterviewHintGap
	err := r.db.WithContext(ctx).Where("resolved_at IS NULL").Order("last_seen_at DESC").Limit(limit).Find(&out).Error
	return out, err
}
