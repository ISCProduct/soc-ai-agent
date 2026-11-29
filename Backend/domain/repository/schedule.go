package repository

import (
	"Backend/internal/models"
	"context"
	"time"
)

// ScheduleRepository は選考スケジュールの永続化インターフェース。
type ScheduleRepository interface {
	Create(event *models.ScheduleEvent) error
	FindByID(id uint) (*models.ScheduleEvent, error)
	Update(event *models.ScheduleEvent) error
	// UpdateGoogleCalendarEventID は Google イベント ID だけを更新する。
	// カレンダー同期が作成直後の全列 Save をすると、その間の編集が巻き戻り、
	// 削除済み予定が再作成される。
	UpdateGoogleCalendarEventID(ctx context.Context, id uint, googleEventID string) error
	Delete(id uint) error
	ListByUser(userID uint) ([]models.ScheduleEvent, error)
	ListByUserAndRange(userID uint, from, to time.Time) ([]models.ScheduleEvent, error)
}
