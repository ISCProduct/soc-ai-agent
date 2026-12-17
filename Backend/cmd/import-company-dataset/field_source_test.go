package main

import (
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

// SOCAIAGENT-1002: CSV 取込（適用・復元）で公式サイトURLを変えたら、元の出所を消す（管理画面の手入力と同じ扱い）。
// 出所が公的ソースのまま残ると、別のURLを IR の取り込みが公的なものとして読んでしまう。
func TestApplyCompanySnapshot_URLを変えたら出所を消す(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantSrc string
	}{
		{"URLを変えた", "https://changed.example.invalid/", ""},
		{"同じURL", "https://kakuu.example.invalid/", companyfetch.FieldSrcGBiz},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := models.Company{WebsiteURL: "https://kakuu.example.invalid/",
				FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcGBiz, companyfetch.FieldLocation: companyfetch.FieldSrcHoujin}}
			s := snapshotCompany(c)
			s.WebsiteURL = tt.url
			applyCompanySnapshot(&c, s)
			if got := c.FieldSources[companyfetch.FieldWebsiteURL]; got != tt.wantSrc {
				t.Errorf("出所 = %q, want %q", got, tt.wantSrc)
			}
			if c.FieldSources[companyfetch.FieldLocation] != companyfetch.FieldSrcHoujin {
				t.Error("ほかの項目の出所まで消した")
			}
		})
	}
}
