package models

import "time"

// InterviewHintGap は面接練習で面接傾向を出せなかった企業。テーブルは migrations/20261207072902。
// 管理画面に一覧で出し、管理者が企業情報を取りに行けるようにする。
type InterviewHintGap struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	CompanyName string `gorm:"size:191;not null" json:"company_name"`
	CompanyID   *uint  `json:"company_id"`
	Position    string `gorm:"size:100;not null;default:''" json:"position"`
	// ReporterUserID は最初に報告した学生。管理画面には出さない。
	ReporterUserID uint       `gorm:"not null" json:"-"`
	MissCount      uint       `gorm:"not null;default:1" json:"miss_count"`
	FirstSeenAt    time.Time  `json:"first_seen_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ResolvedAt     *time.Time `json:"resolved_at"`
}

func (InterviewHintGap) TableName() string { return "interview_hint_gaps" }
