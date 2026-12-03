package models

import (
	"Backend/internal/services/houjinbangou"
	"testing"
)

// TestSeedCompanyRelationsCorporateNumbers はシードにハードコードされた法人番号が
// 検査用数字の整合する値であることを検証する。
//
// かつてこのシードには登記に存在しない法人番号が 8 件含まれており、親会社側の
// gBizINFO 同期が永久に 404 で失敗していた。外部APIを叩かずに再発を検出する。
func TestSeedCompanyRelationsCorporateNumbers(t *testing.T) {
	type entry struct {
		label  string
		number string
	}

	var entries []entry
	for _, spec := range factCapitalRelations {
		entries = append(entries,
			entry{label: spec.parentName, number: spec.parentCorpNum},
			entry{label: spec.childName, number: spec.childCorpNum},
		)
	}
	for _, spec := range factBusinessRelations {
		entries = append(entries,
			entry{label: spec.fromName, number: spec.fromCorpNum},
			entry{label: spec.toName, number: spec.toCorpNum},
		)
	}
	for _, spec := range supplementalFactCapitalRelations {
		entries = append(entries,
			entry{label: spec.parentName, number: spec.parentCorpNum},
			entry{label: spec.childName, number: spec.childCorpNum},
		)
	}

	if len(entries) == 0 {
		t.Fatal("シードに法人番号が 1 件も無い")
	}

	for _, e := range entries {
		t.Run(e.label+"/"+e.number, func(t *testing.T) {
			if !houjinbangou.ValidateNumber(e.number) {
				t.Errorf("法人番号 %q (%s) の検査用数字が不正。国税庁APIで正しい番号を確認すること", e.number, e.label)
			}
		})
	}
}

func TestSupplementalNTTRelationsAreTheVerifiedSet(t *testing.T) {
	const parentCorporateNumber = "9010601021385"
	want := map[string]float64{
		"6010601062093": 100, // 株式会社NTTデータ
		"2011101056358": 100, // 株式会社NTTデータ・アイ
		"6010601032609": 100, // NTTデータ・カスタマサービス株式会社
		"4010001012386": 100, // 株式会社NTTデータ・フィナンシャルテクノロジー
		"7010001130664": 100, // 株式会社NTTデータ先端技術
		"9020001021753": 45,  // 株式会社NTTデータMSE
	}

	if len(supplementalFactCapitalRelations) != len(want) {
		t.Fatalf("expected %d source-verified relations, got %d", len(want), len(supplementalFactCapitalRelations))
	}
	for _, spec := range supplementalFactCapitalRelations {
		ratio, ok := want[spec.childCorpNum]
		if !ok {
			t.Errorf("unexpected child corporate number %s", spec.childCorpNum)
			continue
		}
		delete(want, spec.childCorpNum)
		if spec.parentCorpNum != parentCorporateNumber {
			t.Errorf("child %s has unexpected parent %s", spec.childCorpNum, spec.parentCorpNum)
		}
		if spec.relationType != "capital_subsidiary" || spec.ratio != ratio {
			t.Errorf("child %s has relation type %q and ratio %v; want capital_subsidiary and %v", spec.childCorpNum, spec.relationType, spec.ratio, ratio)
		}
	}
	for missing := range want {
		t.Errorf("missing verified child corporate number %s", missing)
	}
}
