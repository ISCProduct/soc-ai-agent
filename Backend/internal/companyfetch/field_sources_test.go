package companyfetch

import "testing"

func TestFieldSourceMayReplace(t *testing.T) {
	tests := []struct {
		name            string
		field, cur, src string
		want            bool
	}{
		{"企業の自己申告は AI で置き換えない", FieldDescription, FieldSrcCompany, FieldSrcAI, false},
		{"企業の自己申告は公式（gBiz）でも置き換えない", FieldDescription, FieldSrcCompany, FieldSrcGBiz, false},
		{"企業の自己申告は取得元不明でも置き換えない", FieldDescription, FieldSrcCompany, "", false},
		{"企業の自己申告は企業の自己申告で置き換える", FieldDescription, FieldSrcCompany, FieldSrcCompany, true},
		{"AI の値は企業の自己申告で置き換える", FieldDescription, FieldSrcAI, FieldSrcCompany, true},
		{"未記録は AI で置き換える", FieldIndustry, "", FieldSrcAI, true},
		{"AI の値は AI で置き換える", FieldIndustry, FieldSrcAI, FieldSrcAI, true},
		{"公式の値は AI で置き換えない", FieldIndustry, FieldSrcGBiz, FieldSrcAI, false},
		{"取得元不明の src は置き換える", FieldIndustry, FieldSrcGBiz, "", true},
		{"表に無い src は置き換えない", FieldIndustry, FieldSrcAI, "unknown", false},
		{"表に無い cur は最も弱いとみなす", FieldIndustry, "unknown", FieldSrcAI, true},
		{"技術スタックは企業の自己申告の対象外", FieldTechStack, FieldSrcAI, FieldSrcCompany, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FieldSourceMayReplace(tt.field, tt.cur, tt.src); got != tt.want {
				t.Fatalf("FieldSourceMayReplace(%q, %q, %q) = %v, want %v", tt.field, tt.cur, tt.src, got, tt.want)
			}
		})
	}
}
