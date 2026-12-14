package models

import "time"

// 外部連携の認証情報の種類（SOCAIAGENT-857）。
const (
	IntegrationClientKindOAuth  = "oauth"   // OAuth 2.0 client credentials（推奨）
	IntegrationClientKindAPIKey = "api_key" // 固定 API キー（OAuth を実装できない送り手向け）
)

// 外部連携の認証情報の状態。
const (
	IntegrationClientStatusActive  = "active"
	IntegrationClientStatusRevoked = "revoked"
)

// IntegrationClient は学校向け外部 API の認証情報（SOCAIAGENT-857）。
//
// 学校ごとに発行する。秘密の値は保存せず SecretHash（SHA-256 の16進）だけを持つ。
// JSON に SecretHash は出さない。
//
// スキーマは migrations/20261214221734_create_integration_clients で管理。
type IntegrationClient struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	SchoolID   uint       `gorm:"not null" json:"school_id"`
	Name       string     `gorm:"type:varchar(100);not null" json:"name"`
	Kind       string     `gorm:"type:varchar(16);not null" json:"kind"`
	ClientID   string     `gorm:"type:varchar(64);not null;uniqueIndex:uk_integration_clients_client_id" json:"client_id"`
	SecretHash string     `gorm:"type:char(64);not null" json:"-"`
	Scopes     string     `gorm:"type:varchar(255);not null" json:"-"` // 空白区切り
	Status     string     `gorm:"type:varchar(16);not null;default:active" json:"status"`
	CreatedBy  uint       `gorm:"not null" json:"-"`
	RevokedAt  *time.Time `json:"revoked_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (IntegrationClient) TableName() string {
	return "integration_clients"
}
