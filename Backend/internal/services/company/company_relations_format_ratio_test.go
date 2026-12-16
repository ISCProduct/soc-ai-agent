package company

import (
	"testing"

	"Backend/internal/models"
)

// 関係の取得結果（RelationEntry）にも、出典の無い比率（AI 推定・旧データ）は載せない。出典つきの比率はそのまま（SOCAIAGENT-1001）。社名は架空。
func TestRelationsToEntries_HidesUnsourcedRatio(t *testing.T) {
	ratio := func(v float64) *float64 { return &v }
	parentID, childA, childB := uint(1), uint(2), uint(3)
	got := relationsToEntries(1, []models.CompanyRelation{
		{ParentID: &parentID, ChildID: &childA, Child: &models.Company{Name: "架空A株式会社"}, RelationType: "capital_subsidiary",
			Ratio: ratio(100), SourceType: "legacy", VerificationStatus: "legacy"},
		{ParentID: &parentID, ChildID: &childB, Child: &models.Company{Name: "架空B株式会社"}, RelationType: "capital_subsidiary",
			Ratio: ratio(51), SourceType: "edinet", VerificationStatus: "verified"},
	})
	if len(got) != 2 {
		t.Fatalf("件数 = %d, want 2", len(got))
	}
	if got[0].Ratio != nil {
		t.Errorf("出典の無い比率を載せた: %v", *got[0].Ratio)
	}
	if got[1].Ratio == nil || *got[1].Ratio != 51 {
		t.Errorf("出典つきの比率 = %v, want 51", got[1].Ratio)
	}
}
