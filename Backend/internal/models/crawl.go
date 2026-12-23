package models

import "time"

// CrawlSource stores schedule and source metadata for automated ingestion.
//
// ScheduleDay・IsActive に GORM の default タグは付けない。付けると Create のとき 0（日曜）・false（無効）が
// 既定値（1・true）に置き換わる（SOCAIAGENT-960）。作るときは値を明示する。
type CrawlSource struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Name         string     `gorm:"type:varchar(255);not null" json:"name"`
	TargetType   string     `gorm:"type:varchar(50);not null" json:"target_type"`   // company, popular_companies, etc
	SourceType   string     `gorm:"type:varchar(50)" json:"source_type"`            // official, job_site, manual
	SourceURL    string     `gorm:"type:varchar(500)" json:"source_url"`            // crawler target URL
	ScheduleType string     `gorm:"type:varchar(20);not null" json:"schedule_type"` // daily, weekly, monthly
	ScheduleDay  int        `json:"schedule_day"`                                   // unused for daily; 0-6 weekly; 1-31 monthly
	ScheduleTime string     `gorm:"type:varchar(10);not null" json:"schedule_time"` // HH:MM（日本時間。コンテナの TZ に依らない）
	IsActive     bool       `json:"is_active"`
	LastRunAt    *time.Time `json:"last_run_at,omitempty"`
	NextRunAt    *time.Time `json:"next_run_at,omitempty"`
	// ProgressCursor は処理済みの位置（EDINET なら最後に処理した書類一覧の日付 YYYY-MM-DD）。
	ProgressCursor string    `gorm:"type:varchar(64);not null;default:''" json:"progress_cursor,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CrawlRun tracks execution history for a source.
type CrawlRun struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	SourceID  uint        `gorm:"index" json:"source_id"`
	Source    CrawlSource `gorm:"foreignKey:SourceID"`
	Status    string      `gorm:"type:varchar(20);not null" json:"status"` // running, success, failed
	Message   string      `gorm:"type:text" json:"message"`
	StartedAt time.Time   `json:"started_at"`
	EndedAt   *time.Time  `json:"ended_at,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}
