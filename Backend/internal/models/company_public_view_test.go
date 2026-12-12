package models

import (
	"reflect"
	"testing"
)

func TestIsCorporateNumberResolved(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"13桁の数字", "1234567890123", true},
		{"前後の空白は許容", " 1234567890123 ", true},
		{"空", "", false},
		{"空白のみ", "   ", false},
		{"12桁", "123456789012", false},
		{"14桁", "12345678901234", false},
		{"数字以外を含む", "12345678901ab", false},
		{"全角数字", "１２３４５６７８９０１２３", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsCorporateNumberResolved(tt.in); got != tt.want {
				t.Fatalf("IsCorporateNumberResolved(%q)=%v want %v", tt.in, got, tt.want)
			}
		})
	}
}

func filledCompany(number string) Company {
	return Company{
		ID: 1, Name: "合成株式会社", Location: "東京都", WebsiteURL: "https://example.com", LogoURL: "https://example.com/l.png",
		Industry: "IT", CorporateNumber: number, SourceType: "web_search", SourceURL: "https://example.com/s",
		Description: "AI説明", EmployeeCount: 100, EmployeeCountBasis: "standalone", FoundedYear: 2000,
		Culture: "文化", WorkStyle: "リモート", WelfareDetails: "福利", TechStack: "[\"Go\"]", InfraStack: "[\"AWS\"]",
		CicdTools: "[\"GHA\"]", DevelopmentStyle: "スクラム", MainBusiness: "受託", AverageAge: 30, FemaleRatio: 40,
		LastModelUsed: "m", LastFetchConfidence: "low", InfoPromptVersion: "v1",
		IsVerified: true, // 課金・認証済みでもゲートは緩めない
	}
}

func TestPublicView_未解決はAI由来を返さない(t *testing.T) {
	for _, number := range []string{"", "123"} {
		in := filledCompany(number)
		got := PublicView(in)
		if !got.BasicOnly {
			t.Fatalf("BasicOnly が立つはず: %q", number)
		}
		// 残す基本情報
		if got.Name != in.Name || got.Location != in.Location || got.WebsiteURL != in.WebsiteURL || got.LogoURL != in.LogoURL ||
			got.Industry != in.Industry || got.SourceType != in.SourceType || got.SourceURL != in.SourceURL {
			t.Fatalf("基本情報は残す: %+v", got)
		}
		// AI 由来
		if got.Description != "" || got.EmployeeCount != 0 || got.EmployeeCountBasis != "" || got.FoundedYear != 0 ||
			got.Culture != "" || got.WorkStyle != "" || got.WelfareDetails != "" || got.TechStack != "" ||
			got.InfraStack != "" || got.CicdTools != "" || got.DevelopmentStyle != "" || got.MainBusiness != "" ||
			got.AverageAge != 0 || got.FemaleRatio != 0 || got.LastModelUsed != "" || got.LastFetchConfidence != "" || got.InfoPromptVersion != "" {
			t.Fatalf("AI 由来の項目が残っている: %+v", got)
		}
		if in.Description == "" {
			t.Fatal("引数を書き換えてはいけない")
		}
	}
}

func TestPublicView_解決済みはそのまま(t *testing.T) {
	in := filledCompany("1234567890123")
	got := PublicView(in)
	if got.BasicOnly || !reflect.DeepEqual(got, in) {
		t.Fatalf("解決済みは変えない: %+v", got)
	}
}

func TestPublicViews(t *testing.T) {
	got := PublicViews([]Company{filledCompany(""), filledCompany("1234567890123")})
	if !got[0].BasicOnly || got[0].Description != "" || got[1].BasicOnly || got[1].Description == "" {
		t.Fatalf("%+v", got)
	}
}
