package models

import "time"

// NotificationSetting は学生ごとの予定の通知の設定（SOCAIAGENT-603）。
// テーブルは migrations/20261212212827。行が無ければ DefaultNotificationSetting として扱う。
type NotificationSetting struct {
	UserID            uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	ScheduleDayBefore bool      `gorm:"not null;default:true" json:"schedule_day_before"`
	ScheduleSameDay   bool      `gorm:"not null;default:true" json:"schedule_same_day"`
	ScheduleEmail     bool      `gorm:"not null;default:false" json:"schedule_email"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func (NotificationSetting) TableName() string { return "notification_settings" }

// DefaultNotificationSetting は設定の行が無い学生の初期値。
// メールはオフ（オンにすると、本番で全学生に一斉にメールが届き始めるため）。
func DefaultNotificationSetting(userID uint) NotificationSetting {
	return NotificationSetting{UserID: userID, ScheduleDayBefore: true, ScheduleSameDay: true, ScheduleEmail: false}
}
