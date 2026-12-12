package repositories

import (
	"Backend/internal/models"
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ScheduleRepository struct {
	db *gorm.DB
}

func NewScheduleRepository(db *gorm.DB) *ScheduleRepository {
	return &ScheduleRepository{db: db}
}

func (r *ScheduleRepository) Create(event *models.ScheduleEvent) error {
	return r.db.Create(event).Error
}

func (r *ScheduleRepository) FindByID(id uint) (*models.ScheduleEvent, error) {
	var event models.ScheduleEvent
	if err := r.db.First(&event, id).Error; err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *ScheduleRepository) Update(event *models.ScheduleEvent) error {
	return r.db.Save(event).Error
}

func (r *ScheduleRepository) UpdateGoogleCalendarEventID(ctx context.Context, id uint, googleEventID string) error {
	return r.db.WithContext(ctx).Model(&models.ScheduleEvent{}).
		Where("id = ?", id).
		Update("google_calendar_event_id", googleEventID).Error
}

func (r *ScheduleRepository) Delete(id uint) error {
	return r.db.Delete(&models.ScheduleEvent{}, id).Error
}

func (r *ScheduleRepository) ListByUser(userID uint) ([]models.ScheduleEvent, error) {
	var events []models.ScheduleEvent
	if err := r.db.Where("user_id = ?", userID).Order("scheduled_at asc").Find(&events).Error; err != nil {
		return nil, err
	}
	return events, nil
}

func (r *ScheduleRepository) ListByUserAndRange(userID uint, from, to time.Time) ([]models.ScheduleEvent, error) {
	var events []models.ScheduleEvent
	if err := r.db.
		Where("user_id = ? AND scheduled_at >= ? AND scheduled_at < ?", userID, from, to).
		Order("scheduled_at asc").
		Find(&events).Error; err != nil {
		return nil, err
	}
	return events, nil
}

// 以下は Google カレンダー連携中の利用者向け（SOCAIAGENT-830）。予定の保存と同期の送信待ち
// （calendar_sync_jobs）を同じトランザクションで書く。保存できたのに送信待ちが残らない、が起きない。

// CreateWithCalendarSync は予定を作り、送信待ちを入れる。eventID は Google に作る予定の ID。
func (r *ScheduleRepository) CreateWithCalendarSync(ctx context.Context, event *models.ScheduleEvent, eventID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(event).Error; err != nil {
			return err
		}
		return enqueueCalendarUpsert(tx, event.ID, event.UserID, eventID)
	})
}

// UpdateWithCalendarSync は予定を更新し、送信待ちを入れる。eventID は Google にまだ無いとき作る予定の ID。
func (r *ScheduleRepository) UpdateWithCalendarSync(ctx context.Context, event *models.ScheduleEvent, eventID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// google_calendar_event_id は同期する側だけが書く。古い値で上書きしない。
		if err := tx.Model(event).Omit("google_calendar_event_id").Save(event).Error; err != nil {
			return err
		}
		return enqueueCalendarUpsert(tx, event.ID, event.UserID, eventID)
	})
}

// DeleteWithCalendarSync は予定を消し、Google の予定を消す送信待ちを入れる。
// 消す Google の ID は、行ロックを取ってこのトランザクションの中で読み直す。先に読んだ値を使うと、
// その後に同期する側が作成を終えていた場合に古い（空の）ID で送信待ちを作り、Google に予定が残る。
// 空なら、作成時に決めた ID が送信待ちに残る。
func (r *ScheduleRepository) DeleteWithCalendarSync(ctx context.Context, id, userID uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var googleEventIDs []sql.NullString
		if err := tx.Model(&models.ScheduleEvent{}).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", id).Pluck("google_calendar_event_id", &googleEventIDs).Error; err != nil {
			return err
		}
		googleEventID := ""
		if len(googleEventIDs) > 0 {
			googleEventID = googleEventIDs[0].String
		}
		if err := tx.Delete(&models.ScheduleEvent{}, id).Error; err != nil {
			return err
		}
		now := time.Now()
		return tx.Exec(
			"INSERT INTO calendar_sync_jobs (schedule_id, user_id, google_event_id, revision, attempts, next_attempt_at, created_at, updated_at) "+
				"VALUES (?, ?, NULLIF(?, ''), 1, 0, ?, ?, ?) "+
				"ON DUPLICATE KEY UPDATE revision = revision + 1, attempts = 0, next_attempt_at = VALUES(next_attempt_at), failed_at = NULL, "+
				"google_event_id = COALESCE(NULLIF(?, ''), google_event_id), updated_at = VALUES(updated_at)",
			id, userID, googleEventID, now, now, now, googleEventID,
		).Error
	})
}

// enqueueCalendarUpsert は送信待ちを入れる。予定ごとに1行で、続けて編集しても行は増えない。
// 作成時に決めた ID は最初の1つを残す（やり直しても同じ ID で送り、二重に作らない）。
// 時刻は MySQL の NOW() ではなくアプリの時刻を使う。確保の比較（ClaimDue）もアプリの時刻なので、
// DB とアプリのタイムゾーンが違っても next_attempt_at がずれない。
func enqueueCalendarUpsert(tx *gorm.DB, scheduleID, userID uint, eventID string) error {
	now := time.Now()
	return tx.Exec(
		"INSERT INTO calendar_sync_jobs (schedule_id, user_id, google_event_id, revision, attempts, next_attempt_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, 1, 0, ?, ?, ?) "+
			"ON DUPLICATE KEY UPDATE revision = revision + 1, attempts = 0, next_attempt_at = VALUES(next_attempt_at), failed_at = NULL, "+
			"google_event_id = COALESCE(google_event_id, VALUES(google_event_id)), updated_at = VALUES(updated_at)",
		scheduleID, userID, eventID, now, now, now,
	).Error
}

// SetGoogleEventID は Google に作った予定の ID だけを書く。予定の他の列（学生の編集）は触らない。
func (r *ScheduleRepository) SetGoogleEventID(ctx context.Context, id uint, googleEventID string) error {
	return r.db.WithContext(ctx).Model(&models.ScheduleEvent{}).Where("id = ?", id).
		Update("google_calendar_event_id", googleEventID).Error
}
