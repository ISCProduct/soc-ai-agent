package models

import "time"

// CalendarSyncJob は Google カレンダーへの同期の送信待ち（SOCAIAGENT-830）。予定ごとに1行。
type CalendarSyncJob struct {
	ID         uint `gorm:"primaryKey"`
	ScheduleID uint `gorm:"not null;uniqueIndex"`
	UserID     uint `gorm:"not null;index"`
	// 作成時にこちらで決めた Google の予定 ID、または削除する予定の ID。
	GoogleEventID *string `gorm:"size:255"`
	// 書き込みのたびに増える。処理中に予定が編集されたかを見分ける。
	Revision      int       `gorm:"not null;default:1"`
	Attempts      int       `gorm:"not null;default:0"`
	NextAttemptAt time.Time `gorm:"not null;index"`
	LockedUntil   *time.Time
	FailedAt      *time.Time
	LastError     string `gorm:"size:500"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
