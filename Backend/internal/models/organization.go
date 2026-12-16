package models

import (
	"encoding/json"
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
	// EmailDomains は学園のメールのドメイン（SOCAIAGENT-987）。カンマ区切り・小文字。JSON では配列で返す。
	// システム管理者だけが変えられる。ログイン・新規登録で学園を判別するのに使う。
	EmailDomains string    `gorm:"size:1000;not null;default:''" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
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

// SplitEmailDomains はカンマ区切りのドメインを、小文字・前後の空白なし・重複なしの一覧にする。空の要素は捨てる。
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
