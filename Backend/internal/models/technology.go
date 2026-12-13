package models

import "time"

// Technology は技術のマスター（SOCAIAGENT-920）。
// スキーマは migrations/20261213160000_create_technologies.up.sql で管理。
// Aliases は検索用の別名（カンマ区切り）で、画面には返さない。
type Technology struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `json:"name"`
	Aliases   string    `json:"-"`
	Category  string    `json:"category"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (Technology) TableName() string { return "technologies" }

// UserTechnology は学生の技術と3段階の自己評価（SOCAIAGENT-920）。
// スキーマは migrations/20261213160100_create_user_technologies.up.sql で管理。
type UserTechnology struct {
	ID           uint `gorm:"primaryKey"`
	UserID       uint `gorm:"not null"`
	TechnologyID uint `gorm:"not null"`
	Level        int  `gorm:"not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (UserTechnology) TableName() string { return "user_technologies" }
