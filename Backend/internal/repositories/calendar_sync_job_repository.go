package repositories

import (
	"Backend/internal/models"
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CalendarSyncJobRepository は Google カレンダー同期の送信待ち（calendar_sync_jobs）を扱う（SOCAIAGENT-830）。
// 書き込みは ScheduleRepository の *WithCalendarSync が予定の保存と同じトランザクションで行う。
type CalendarSyncJobRepository struct {
	db *gorm.DB
}

func NewCalendarSyncJobRepository(db *gorm.DB) *CalendarSyncJobRepository {
	return &CalendarSyncJobRepository{db: db}
}

// ClaimDue は処理してよい行を最大 limit 件確保する。確保した行には lease の間 locked_until が入り、
// 他のタスクは拾わない。処理の途中でプロセスが落ちても、期限が切れれば拾い直される。
func (r *CalendarSyncJobRepository) ClaimDue(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]models.CalendarSyncJob, error) {
	return r.claim(ctx, now, lease, "1 = 1", limit)
}

// ClaimBySchedule は予定1件の行を確保する。無いか、他が処理中なら nil。
func (r *CalendarSyncJobRepository) ClaimBySchedule(ctx context.Context, scheduleID uint, now time.Time, lease time.Duration) (*models.CalendarSyncJob, error) {
	jobs, err := r.claim(ctx, now, lease, "schedule_id = ?", 1, scheduleID)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

func (r *CalendarSyncJobRepository) claim(ctx context.Context, now time.Time, lease time.Duration, cond string, limit int, args ...any) ([]models.CalendarSyncJob, error) {
	var jobs []models.CalendarSyncJob
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// SKIP LOCKED で、別のタスクが確保中の行を待たずに飛ばす（MySQL 8）。
		q := tx.Where("failed_at IS NULL AND next_attempt_at <= ? AND (locked_until IS NULL OR locked_until < ?)", now, now).
			Where(cond, args...).
			Order("next_attempt_at").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		if err := q.Find(&jobs).Error; err != nil {
			return err
		}
		if len(jobs) == 0 {
			return nil
		}
		ids := make([]uint, len(jobs))
		// locked_until は確保ごとの目印も兼ねる（ownedBy）。列は datetime(3) なので、
		// 照合で一致するようミリ秒に切り捨てる。同じ行の確保し直しは期限の後なので、値は必ず前より大きい。
		until := now.Add(lease).Truncate(time.Millisecond)
		for i := range jobs {
			ids[i] = jobs[i].ID
			jobs[i].LockedUntil = &until
		}
		return tx.Model(&models.CalendarSyncJob{}).Where("id IN ?", ids).Update("locked_until", until).Error
	})
	return jobs, err
}

// ownedBy は、job を確保したタスクがまだその行を確保しているときだけ当たる条件。
// 期限が切れて別のタスクが確保し直していれば locked_until が変わっているので、古いタスクは何も書かない。
func ownedBy(db *gorm.DB, job models.CalendarSyncJob) *gorm.DB {
	q := db.Where("id = ?", job.ID)
	if job.LockedUntil == nil {
		return q.Where("locked_until IS NULL")
	}
	return q.Where("locked_until = ?", *job.LockedUntil)
}

// Done は同期できた行を消す。処理中に予定が編集されていれば（revision が違えば）残し、確保だけ外す。
func (r *CalendarSyncJobRepository) Done(ctx context.Context, job models.CalendarSyncJob) error {
	res := ownedBy(r.db.WithContext(ctx), job).Where("revision = ?", job.Revision).Delete(&models.CalendarSyncJob{})
	if res.Error != nil {
		return res.Error
	}
	return r.releaseIfEdited(ctx, job, res.RowsAffected)
}

// Retry は失敗を記録し、next に再び処理する。
func (r *CalendarSyncJobRepository) Retry(ctx context.Context, job models.CalendarSyncJob, next time.Time, lastError string) error {
	return r.finish(ctx, job, map[string]any{
		"attempts": job.Attempts + 1, "next_attempt_at": next, "locked_until": nil, "last_error": lastError,
	})
}

// Fail は直らない失敗、またはやり直しの上限として、以後拾わないようにする。
func (r *CalendarSyncJobRepository) Fail(ctx context.Context, job models.CalendarSyncJob, at time.Time, lastError string) error {
	return r.finish(ctx, job, map[string]any{
		"attempts": job.Attempts + 1, "failed_at": at, "locked_until": nil, "last_error": lastError,
	})
}

func (r *CalendarSyncJobRepository) finish(ctx context.Context, job models.CalendarSyncJob, cols map[string]any) error {
	res := ownedBy(r.db.WithContext(ctx).Model(&models.CalendarSyncJob{}), job).
		Where("revision = ?", job.Revision).Updates(cols)
	if res.Error != nil {
		return res.Error
	}
	return r.releaseIfEdited(ctx, job, res.RowsAffected)
}

// releaseIfEdited は、処理中に編集が来て行を書けなかったとき確保だけ外す。
// 外さないと、新しい編集の同期が確保の期限（数分）まで待たされる。別のタスクの確保は外さない。
func (r *CalendarSyncJobRepository) releaseIfEdited(ctx context.Context, job models.CalendarSyncJob, affected int64) error {
	if affected > 0 {
		return nil
	}
	return ownedBy(r.db.WithContext(ctx).Model(&models.CalendarSyncJob{}), job).Update("locked_until", nil).Error
}

// RetryFailedForUser はあきらめた行を拾い直す。カレンダーを連携し直したときに呼ぶ。
func (r *CalendarSyncJobRepository) RetryFailedForUser(ctx context.Context, userID uint, now time.Time) error {
	return r.db.WithContext(ctx).Model(&models.CalendarSyncJob{}).
		Where("user_id = ? AND failed_at IS NOT NULL", userID).
		Updates(map[string]any{"failed_at": nil, "attempts": 0, "next_attempt_at": now}).Error
}

// PurgeFailed は before より前にあきらめた行を消す。
func (r *CalendarSyncJobRepository) PurgeFailed(ctx context.Context, before time.Time) error {
	return r.db.WithContext(ctx).Where("failed_at < ?", before).Delete(&models.CalendarSyncJob{}).Error
}
