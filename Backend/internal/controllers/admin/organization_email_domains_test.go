package admin

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"Backend/internal/services/organization"

	"github.com/labstack/echo/v4"
)

// 学園のメールのドメインの誤りは 400、重複は 409 で返す（SOCAIAGENT-987）。理由の文はそのまま管理画面に出す。
func TestMapOrgError_EmailDomains(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"ドメインの形", fmt.Errorf("%w: x", organization.ErrInvalidEmailDomain), http.StatusBadRequest},
		{"ドメインが長すぎる", organization.ErrEmailDomainsTooLong, http.StatusBadRequest},
		{"ドメインの重複", fmt.Errorf("%w: a.example.ac.jp", organization.ErrEmailDomainTaken), http.StatusConflict},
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
