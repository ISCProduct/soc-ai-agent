package repositories

import (
	"context"
	"time"
	"unicode/utf8"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// maxOpenHintGaps は未対応として持つ行の上限。偽の企業名で表が膨らみ続けないようにする。
const maxOpenHintGaps = 500

// maxOpenHintGapsPerReporter は学生1人が新しく足せる未対応の行の上限。
const maxOpenHintGapsPerReporter = 20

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

// Record は面接傾向を出せなかったことを記録する。同じ企業名の行があれば回数を足し、
// 対応済みにしたものでも再び起きたら一覧へ戻す（resolved_at を空にする）。
//
// 新しい企業名は、未対応が全体で maxOpenHintGaps 件、報告した学生1人あたり
// maxOpenHintGapsPerReporter 件に達していたら足さない（偽の名前で一覧を埋められないように）。
func (r *InterviewHintGapRepository) Record(ctx context.Context, companyName string, companyID *uint, position string, reporterUserID uint, at time.Time) error {
	name := truncateRunes(companyName, 191)
	pos := truncateRunes(position, 100)
	db := r.db.WithContext(ctx)
	res := db.Exec(
		`UPDATE interview_hint_gaps
		 SET miss_count = miss_count + 1, company_id = COALESCE(?, company_id), position = ?, last_seen_at = ?, resolved_at = NULL
		 WHERE company_name = ?`,
		companyID, pos, at, name,
	)
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}
	var open, mine int64
	if err := db.Model(&models.InterviewHintGap{}).Where("resolved_at IS NULL").Count(&open).Error; err != nil {
		return err
	}
	if err := db.Model(&models.InterviewHintGap{}).Where("resolved_at IS NULL AND reporter_user_id = ?", reporterUserID).Count(&mine).Error; err != nil {
		return err
	}
	// ponytail: 件数確認と挿入の間の競合で上限を数件超えうる。一覧の荒らし対策なので許容する
	if open >= maxOpenHintGaps || mine >= maxOpenHintGapsPerReporter {
		return nil
	}
	// 同時に同じ名前が来たときは一意制約にぶつかるので、その場合は回数を足すだけにする
	return db.Exec(
		`INSERT INTO interview_hint_gaps (company_name, company_id, position, reporter_user_id, miss_count, first_seen_at, last_seen_at)
		 VALUES (?, ?, ?, ?, 1, ?, ?)
		 ON DUPLICATE KEY UPDATE miss_count = miss_count + 1, company_id = COALESCE(VALUES(company_id), company_id),
		   position = VALUES(position), last_seen_at = VALUES(last_seen_at), resolved_at = NULL`,
		name, companyID, pos, reporterUserID, at, at,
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

// ListOpen は未対応のものを、回数の多い順（同じなら最後に起きた順）に最大 limit 件返す。
// 何人もの学生が選ぶ企業ほど上に来るので、1回きりの偽の名前に押し出されにくい。
func (r *InterviewHintGapRepository) ListOpen(ctx context.Context, limit int) ([]models.InterviewHintGap, error) {
	var out []models.InterviewHintGap
	err := r.db.WithContext(ctx).Where("resolved_at IS NULL").Order("miss_count DESC, last_seen_at DESC").Limit(limit).Find(&out).Error
	return out, err
}
