package models

import "time"

// ApplicationStage は本選考の選考ステップの1ラウンド（SOCAIAGENT-911）。
//
// 段階は戻らないため、応募ごとに同じ段階は1行だけ（UNIQUE）。
// 行が無い応募は「書類（screening）」として扱う。
type ApplicationStage struct {
	ID            uint   `gorm:"primaryKey"`
	ApplicationID uint   `gorm:"not null"`
	Stage         string `gorm:"type:varchar(20);not null"`
	// Result は pending / passed / rejected。
	Result    string `gorm:"type:varchar(20);not null;default:'pending'"`
	DecidedAt *time.Time
	CreatedAt time.Time
}

func (ApplicationStage) TableName() string { return "application_stages" }

// SelectionInterview は本選考の面接の予定（SOCAIAGENT-911）。
//
// OrganizationID は学生の所属学園の写し。教員の閲覧範囲を越境させないために持つ。
type SelectionInterview struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	OrganizationID  uint      `gorm:"not null" json:"-"`
	ApplicationID   uint      `gorm:"not null" json:"application_id"`
	Stage           string    `gorm:"type:varchar(20);not null" json:"stage"`
	ScheduledAt     time.Time `gorm:"not null" json:"scheduled_at"`
	MeetingProvider string    `gorm:"type:varchar(10);not null" json:"meeting_provider"`
	MeetingURL      string    `gorm:"type:varchar(512);not null;column:meeting_url" json:"meeting_url"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"-"`
}

func (SelectionInterview) TableName() string { return "selection_interviews" }
