package models

import "time"

// InterviewSession 面接セッション
type InterviewSession struct {
	ID                uint       `gorm:"primaryKey"`
	OrganizationID    uint       `gorm:"not null;index;column:organization_id" json:"organization_id"`
	UserID            uint       `gorm:"index;not null"`
	Status            string     `gorm:"size:32;index;not null"`
	Language          string     `gorm:"size:16;not null;default:'ja'"`
	InterviewerGender string     `gorm:"size:16;not null;default:'female'"`
	StartedAt         *time.Time `gorm:"index"`
	EndedAt           *time.Time `gorm:"index"`
	EstimatedCostUSD  float64    `gorm:"default:0"`
	TemplateVersion   string     `gorm:"size:32;default:'v1'"`
	CompanyID         uint       `gorm:"index" json:"company_id"`
	Position          string     `gorm:"size:100" json:"position"`
	CompanyName       string     `gorm:"size:255" json:"company_name"`
	// StudentName は管理画面の一覧用に、リポジトリが users から入れる表示用の値（列ではない）。
	// モデルを直接 JSON にしても氏名が出ないよう json からも外す。
	StudentName  string `gorm:"-" json:"-"`
	StudentEmail string `gorm:"-" json:"-"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    *time.Time `gorm:"index"`
}
