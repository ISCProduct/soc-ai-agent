package admin

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/organization"

	"github.com/labstack/echo/v4"
)

// 学園のログインの設定の誤りは 400、重複は 409 で返す（SOCAIAGENT-985）。理由の文はそのまま管理画面に出す。
func TestMapOrgError_LoginSettings(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"方式の誤り", organization.ErrInvalidLoginMethod, http.StatusBadRequest},
		{"ドメインの形", fmt.Errorf("%w: x", organization.ErrInvalidEmailDomain), http.StatusBadRequest},
		{"ドメインが長すぎる", organization.ErrEmailDomainsTooLong, http.StatusBadRequest},
		{"テナント ID の形", organization.ErrInvalidEntraTenantID, http.StatusBadRequest},
		{"Microsoft の項目が足りない", organization.ErrMicrosoftLoginIncomplete, http.StatusBadRequest},
		{"ドメインの重複", fmt.Errorf("%w: a.example.ac.jp", organization.ErrEmailDomainTaken), http.StatusConflict},
		{"テナントの重複", organization.ErrEntraTenantTaken, http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var he *echo.HTTPError
			if !errors.As(mapOrgError(tt.err), &he) {
				t.Fatalf("HTTPError でない: %v", mapOrgError(tt.err))
			}
			if he.Code != tt.want {
				t.Fatalf("status = %d, want %d", he.Code, tt.want)
			}
			if he.Message != tt.err.Error() {
				t.Fatalf("message = %v, want %q", he.Message, tt.err.Error())
			}
		})
	}
}

// 管理者の同意の URL は、方式が Microsoft でテナント ID がある学園にだけ付ける。
func TestAdminOrganizationController_WithConsentURL(t *testing.T) {
	tenant := "a4c016dc-3344-4772-a9f5-36f70ba1bfc0"
	tests := []struct {
		name    string
		org     models.Organization
		builder func(string) string
		want    string
	}{
		{
			name:    "Microsoft の学園",
			org:     models.Organization{LoginMethod: models.OrgLoginMicrosoft, EntraTenantID: &tenant},
			builder: func(tid string) string { return "https://consent/" + tid },
			want:    "https://consent/" + tenant,
		},
		{
			name:    "方式が none",
			org:     models.Organization{LoginMethod: models.OrgLoginNone, EntraTenantID: &tenant},
			builder: func(tid string) string { return "https://consent/" + tid },
		},
		{
			name:    "Microsoft の設定が無い環境",
			org:     models.Organization{LoginMethod: models.OrgLoginMicrosoft, EntraTenantID: &tenant},
			builder: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewAdminOrganizationController(nil)
			c.SetMicrosoftAdminConsentURL(tt.builder)
			org := tt.org
			c.withConsentURL(&org)
			if org.MicrosoftAdminConsentURL != tt.want {
				t.Fatalf("got %q want %q", org.MicrosoftAdminConsentURL, tt.want)
			}
		})
	}
}
