package models

import "time"

// カレンダー連携のプロバイダ（SOCAIAGENT-923）。Microsoft は運営用の Entra テナントができてから実装する。
const (
	CalendarProviderGoogle    = "google"
	CalendarProviderMicrosoft = "microsoft"
)

// CalendarConnection は企業の面接官（company_users）のカレンダー連携（SOCAIAGENT-923）。
//
// refresh token だけを暗号化して持つ。解除したら EncryptedRefreshToken を nil にし、RevokedAt を入れる。
type CalendarConnection struct {
	ID                    uint       `gorm:"primaryKey"`
	CompanyUserID         uint       `gorm:"not null"`
	Provider              string     `gorm:"type:varchar(20);not null"`
	EncryptedRefreshToken *string    `gorm:"type:text"`
	Scopes                string     `gorm:"type:varchar(512);not null"`
	ConnectedAt           *time.Time `gorm:"type:datetime(3)"`
	RevokedAt             *time.Time `gorm:"type:datetime(3)"`
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (CalendarConnection) TableName() string { return "calendar_connections" }

// Active は refresh token を持っていて、解除されていないか。
func (c *CalendarConnection) Active() bool {
	return c != nil && c.RevokedAt == nil && c.EncryptedRefreshToken != nil && *c.EncryptedRefreshToken != ""
}

// CalendarOAuthState は企業のカレンダー連携の OAuth state（使い捨て）と PKCE の code_verifier。
// コールバックで認可コードと完了コードを置き、ログイン中の本人が完了コードを送ったときに連携を保存する。
type CalendarOAuthState struct {
	ID                    uint   `gorm:"primaryKey"`
	StateHash             string `gorm:"type:char(64);not null"`
	CompanyUserID         uint   `gorm:"not null"`
	Provider              string `gorm:"type:varchar(20);not null"`
	EncryptedCodeVerifier string `gorm:"type:text;not null"`
	// EncryptedCode はコールバックで受け取った認可コード（暗号化）。本人が完了コードを送ったときに交換する。
	EncryptedCode  *string `gorm:"type:text"`
	CompletionHash *string `gorm:"type:char(64)"`
	ExpiresAt      time.Time
	ConsumedAt     *time.Time
	CompletedAt    *time.Time
	CreatedAt      time.Time
}

func (CalendarOAuthState) TableName() string { return "calendar_oauth_states" }
