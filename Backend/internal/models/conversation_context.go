package models

import "time"

type ConversationContext struct {
	ID             uint   `gorm:"primaryKey"`
	UserID         uint   `gorm:"not null;index"`
	SessionID      string `gorm:"size:100;not null;index"`
	IndustryIDs    string `gorm:"type:json"`
	JobCategoryIDs string `gorm:"type:json"`
	// DesiredLocation はチャット診断の自由記述などから拾った希望勤務地（SOCAIAGENT-850）。空は未設定。
	DesiredLocation string `gorm:"size:100;not null;default:''"`
	AnswerHistory  string `gorm:"type:text"`
	CurrentPhase   string `gorm:"size:50"`
	// ConsultIntent はホームの「キャリア相談」で選んだ意図（空は未選択）。値は chat.ConsultIntent* を参照。
	// 自由記述の本文は chat_messages にだけ残し、ここには複製しない。
	ConsultIntent string `gorm:"size:30;not null;default:''"`
	TotalScore    int    `gorm:"default:0"`
	// LlmSummary はセッションに対する LLM 生成の診断サマリ（日本語の短い要約）を保存します。
	LlmSummary string `gorm:"type:text" json:"llm_summary,omitempty"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
