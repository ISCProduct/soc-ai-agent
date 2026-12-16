package models

import (
	"testing"
	"time"
)

// SourceRank の 0 は、SOCAIAGENT-1000 のデータ修正（20261216100000）が「推定」とみなす列の条件と同じにする（SOCAIAGENT-1001）。
// 出典の列のどれか1つでも値があれば 1、verified なら 2。
func TestCompanyRelation_SourceRank(t *testing.T) {
	now := time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		rel  CompanyRelation
		want int
	}{
		{"既定値のまま（legacy）は推定", CompanyRelation{SourceType: "legacy", VerificationStatus: "legacy"}, 0},
		{"空の値（作る前の構造体）も推定", CompanyRelation{}, 0},
		{"verified は 2", CompanyRelation{SourceType: "edinet", VerificationStatus: "verified"}, 2},
		{"source_type だけ", CompanyRelation{SourceType: "press_release"}, 1},
		{"verification_status だけ（candidate）", CompanyRelation{VerificationStatus: "candidate"}, 1},
		{"source_url だけ", CompanyRelation{SourceURL: "https://example.com"}, 1},
		{"source_title だけ", CompanyRelation{SourceTitle: "資料"}, 1},
		{"source_locator だけ", CompanyRelation{SourceLocator: "p.3"}, 1},
		{"source_excerpt だけ", CompanyRelation{SourceExcerpt: "抜粋"}, 1},
		{"source_as_of だけ", CompanyRelation{SourceAsOf: &now}, 1},
		{"source_fetched_at だけ", CompanyRelation{SourceFetchedAt: &now}, 1},
		{"取り込み ID だけ", CompanyRelation{DataImportID: "imp-1"}, 1},
		{"シードの説明", CompanyRelation{Description: "記載" + FactRelationDescSuffix}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rel.SourceRank(); got != tt.want {
				t.Errorf("SourceRank() = %d, want %d", got, tt.want)
			}
			if got := tt.rel.HasConfirmedSource(); got != (tt.want > 0) {
				t.Errorf("HasConfirmedSource() = %v, want %v", got, tt.want > 0)
			}
		})
	}
}

func TestIsSeedCapitalPair(t *testing.T) {
	seed := SeedCapitalRelationCorporateNumbers()[0]
	if !IsSeedCapitalPair(seed[0], seed[1]) {
		t.Error("シード一覧の親子はシード")
	}
	if IsSeedCapitalPair(seed[1], seed[0]) {
		t.Error("向きが逆ならシードではない")
	}
	if IsSeedCapitalPair("", "") {
		t.Error("法人番号が空ならシードではない")
	}
}
