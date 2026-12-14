package models

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	OrgStatusActive   = "active"
	OrgStatusDisabled = "disabled"

	OrgRoleOwner  = "owner"
	OrgRoleAdmin  = "admin"
	OrgRoleMember = "member"

	// 簡易契約管理用の料金プラン。entitlement.PlanIDと同じ文字列値を使う
	// (modelsパッケージからentitlementへの依存を増やさないため独自に定義)。
	OrgPlanFree     = "free"
	OrgPlanStandard = "standard"
	OrgPlanPro      = "pro"

	// 学園のログイン方式（SOCAIAGENT-985）。メールのドメインから学園を引き、方式に振り分ける。
	OrgLoginNone      = "none"
	OrgLoginMicrosoft = "microsoft"
	OrgLoginSAML      = "saml"

	// DefaultOrganizationID は既存データを収容するデフォルト組織。
	DefaultOrganizationID   uint = 1
	DefaultOrganizationSlug      = "default"
)

// Organization は契約単位（テナント）を表す。
type Organization struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	Name              string     `gorm:"size:255;not null" json:"name"`
	Slug              string     `gorm:"size:100;uniqueIndex;not null" json:"slug"`
	Status            string     `gorm:"size:20;not null;default:'active';index" json:"status"`
	Plan              string     `gorm:"size:20;not null;default:'free';index" json:"plan"`
	ContractStartDate *time.Time `gorm:"type:date" json:"contract_start_date,omitempty"`
	ContractEndDate   *time.Time `gorm:"type:date" json:"contract_end_date,omitempty"`
	// ログインの設定（SOCAIAGENT-985）。システム管理者だけが変えられる。
	LoginMethod   string  `gorm:"size:16;not null;default:'none'" json:"login_method"`
	EmailDomains  string  `gorm:"size:1000;not null;default:''" json:"-"` // カンマ区切り・小文字。JSON では配列で返す
	EntraTenantID *string `gorm:"size:36" json:"entra_tenant_id"`
	// MicrosoftAdminConsentURL は学校の管理者に渡す「組織全体の同意」の URL。保存はせず、管理画面の応答にだけ付ける。
	MicrosoftAdminConsentURL string    `gorm:"-" json:"microsoft_admin_consent_url,omitempty"`
	CreatedAt                time.Time `json:"created_at"`
	UpdatedAt                time.Time `json:"updated_at"`
}

func (Organization) TableName() string {
	return "organizations"
}

// MarshalJSON は契約日を "YYYY-MM-DD" 形式で返す(更新APIの入力形式と一致させるため)。
func (o Organization) MarshalJSON() ([]byte, error) {
	type alias Organization
	return json.Marshal(struct {
		alias
		ContractStartDate *string  `json:"contract_start_date,omitempty"`
		ContractEndDate   *string  `json:"contract_end_date,omitempty"`
		EmailDomains      []string `json:"email_domains"`
	}{
		alias:             alias(o),
		ContractStartDate: formatDateOnly(o.ContractStartDate),
		ContractEndDate:   formatDateOnly(o.ContractEndDate),
		EmailDomains:      o.EmailDomainList(),
	})
}

// EmailDomainList は学園のメールのドメインの一覧（小文字）。設定が無ければ空のスライス。
func (o Organization) EmailDomainList() []string {
	return SplitEmailDomains(o.EmailDomains)
}

// lowerGUIDPattern は小文字の GUID。
var lowerGUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsLowerGUID は s が小文字の GUID か（Entra のテナント ID・オブジェクト ID）。organizations・common などの名前や大文字は通さない。
func IsLowerGUID(s string) bool {
	return lowerGUIDPattern.MatchString(s)
}

// SplitEmailDomains はカンマ区切りのドメインを、小文字・前後の空白なし・重複なしの一覧にする。空の要素は捨てる。
// 学園の email_domains と学校の SAML の allowed_email_domains で同じ形を使う。
func SplitEmailDomains(s string) []string {
	out := []string{}
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func formatDateOnly(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

// OrganizationMembership はユーザーと組織の所属関係・ロール。
// 現状はユーザーあたり1組織（user_id UNIQUE）とする。
type OrganizationMembership struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	OrganizationID uint      `gorm:"not null;uniqueIndex:idx_org_membership_user_org;index" json:"organization_id"`
	UserID         uint      `gorm:"not null;uniqueIndex:idx_org_membership_user;uniqueIndex:idx_org_membership_user_org" json:"user_id"`
	Role           string    `gorm:"size:20;not null;default:'member';index" json:"role"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (OrganizationMembership) TableName() string {
	return "organization_memberships"
}

// IsOrgAdminRole は組織内の管理者権限を持つか。
func IsOrgAdminRole(role string) bool {
	return role == OrgRoleOwner || role == OrgRoleAdmin
}
