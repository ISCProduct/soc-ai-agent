package models

import (
	"slices"
	"time"
)

// ScheduleStage 選考ステージ
type ScheduleStage string

const (
	StageDocument ScheduleStage = "書類選考"
	StageFirst    ScheduleStage = "1次面接"
	StageSecond   ScheduleStage = "2次面接"
	StageFinal    ScheduleStage = "最終面接"
	StageOffer    ScheduleStage = "内定"
	StageOther    ScheduleStage = "その他"
)

// ScheduleStages は予定に付けられる選考段階の一覧（画面の frontend/lib/student-theme.ts の SCHEDULE_STAGES と同じ）。
var ScheduleStages = []ScheduleStage{StageDocument, StageFirst, StageSecond, StageFinal, StageOffer, StageOther}

// Valid は一覧にある選考段階か（SOCAIAGENT-972）。
func (s ScheduleStage) Valid() bool { return slices.Contains(ScheduleStages, s) }

// 予定の文字列の列の長さ（文字数。下の gorm の size と同じ）。
const (
	ScheduleCompanyNameMaxLen = 255
	ScheduleTitleMaxLen       = 255
	// ScheduleNotesMaxBytes はメモ（TEXT 列）の上限。TEXT はバイト数で決まる（全角は 3 バイト）。
	ScheduleNotesMaxBytes = 65535
)

// ScheduleEvent 選考スケジュールイベント
type ScheduleEvent struct {
	ID                    uint          `gorm:"primaryKey"                  json:"id"`
	UserID                uint          `gorm:"not null;index"              json:"user_id"`
	CompanyName           string        `gorm:"size:255;not null"           json:"company_name"`
	Stage                 ScheduleStage `gorm:"size:50;not null"            json:"stage"`
	Title                 string        `gorm:"size:255"                    json:"title"`
	ScheduledAt           time.Time     `gorm:"not null;index"              json:"scheduled_at"`
	Notes                 string        `gorm:"type:text"                   json:"notes"`
	GoogleCalendarEventID string        `gorm:"size:255"                    json:"google_calendar_event_id,omitempty"`
	CreatedAt             time.Time     `                                   json:"created_at"`
	UpdatedAt             time.Time     `                                   json:"updated_at"`
}
