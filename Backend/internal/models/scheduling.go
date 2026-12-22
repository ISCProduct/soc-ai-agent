package models

import "time"

// 面接の日程調整の状態（SOCAIAGENT-923）。
const (
	SchedulingStatusOpen = "open"
	// SchedulingStatusConfirming は学生が選んだ枠を押さえ、Google に予定を作っている途中。
	SchedulingStatusConfirming = "confirming"
	SchedulingStatusConfirmed  = "confirmed"
	SchedulingStatusCancelled  = "cancelled"
)

// CompanySchedulingSetting は面接を入れてよい時間帯（企業ごと）。行が無ければ平日 9〜18 時（Asia/Tokyo）。
type CompanySchedulingSetting struct {
	CompanyID uint `gorm:"primaryKey;autoIncrement:false"`
	// Weekdays は time.Weekday（0=日〜6=土）のカンマ区切り。
	Weekdays    string `gorm:"type:varchar(20);not null"`
	StartMinute int    `gorm:"not null"`
	EndMinute   int    `gorm:"not null"`
	TimeZone    string `gorm:"type:varchar(64);not null"`
	UpdatedAt   time.Time
}

func (CompanySchedulingSetting) TableName() string { return "company_scheduling_settings" }

// SchedulingRequest は面接の日程調整の依頼。
type SchedulingRequest struct {
	ID            uint `gorm:"primaryKey"`
	CompanyID     uint `gorm:"not null"`
	ApplicationID uint `gorm:"not null"`
	CreatedBy     *uint
	Stage         string `gorm:"type:varchar(20);not null"`
	DurationMin   int    `gorm:"not null"`
	// InterviewerIDs は面接官（company_users.id）。先頭の面接官のカレンダーに予定を作る。
	InterviewerIDs       []uint `gorm:"serializer:json;type:json;not null"`
	TokenHash            string `gorm:"type:char(64);not null"`
	Status               string `gorm:"type:varchar(20);not null"`
	ConfirmedSlotID      *uint
	SelectionInterviewID *uint
	CalendarEventID      *string `gorm:"type:varchar(255)"`
	ConfirmedAt          *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (SchedulingRequest) TableName() string { return "scheduling_requests" }

// SchedulingSlot は日程調整の候補日時。
type SchedulingSlot struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	RequestID uint      `gorm:"not null" json:"-"`
	StartAt   time.Time `gorm:"not null" json:"start_at"`
	EndAt     time.Time `gorm:"not null" json:"end_at"`
}

func (SchedulingSlot) TableName() string { return "scheduling_slots" }
