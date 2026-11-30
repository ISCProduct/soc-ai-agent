package company

import "testing"

// 合成データのみ(10社以内)。公的値=gBiz、AI値=AI補完。
func TestDetectConflicts(t *testing.T) {
	tests := []struct {
		name     string
		official CompanyInfoResult
		ai       CompanyInfoResult
		want     []string
	}{
		{"従業員数が許容差内", CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, CompanyInfoResult{EmployeeCount: 1100, EmployeeCountBasis: "standalone"}, nil},
		{"従業員数が許容差超(同定義)", CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, CompanyInfoResult{EmployeeCount: 1101, EmployeeCountBasis: "standalone"}, []string{FieldEmployeeCount}},
		{"連結と単体は別の数字なので比べない", CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, CompanyInfoResult{EmployeeCount: 5000, EmployeeCountBasis: "consolidated"}, nil},
		{"AIの定義が空は連結扱いで比べない", CompanyInfoResult{EmployeeCount: 1000}, CompanyInfoResult{EmployeeCount: 5000}, nil},
		{"どちらかが未取得は比べない", CompanyInfoResult{EmployeeCount: 0}, CompanyInfoResult{EmployeeCount: 5000, EmployeeCountBasis: "standalone"}, nil},
		{"設立年1年差は許容", CompanyInfoResult{FoundedYear: 1990}, CompanyInfoResult{FoundedYear: 1991}, nil},
		{"設立年2年差は食い違い", CompanyInfoResult{FoundedYear: 1990}, CompanyInfoResult{FoundedYear: 1992}, []string{FieldFoundedYear}},
		{"両方食い違い", CompanyInfoResult{EmployeeCount: 100, EmployeeCountBasis: "standalone", FoundedYear: 2000}, CompanyInfoResult{EmployeeCount: 10, EmployeeCountBasis: "standalone", FoundedYear: 1950}, []string{FieldEmployeeCount, FieldFoundedYear}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectConflicts(&tt.official, &tt.ai)
			if len(got) != len(tt.want) {
				t.Fatalf("got %+v, want %v", got, tt.want)
			}
			for i, c := range got {
				if c.Field != tt.want[i] {
					t.Errorf("field = %s, want %s", c.Field, tt.want[i])
				}
			}
		})
	}
}

func TestDetectConflicts_DiffRatio(t *testing.T) {
	got := DetectConflicts(&CompanyInfoResult{EmployeeCount: 200, EmployeeCountBasis: "standalone"}, &CompanyInfoResult{EmployeeCount: 300, EmployeeCountBasis: "standalone"})
	if len(got) != 1 || got[0].DiffRatio != 0.5 || got[0].Official != 200 || got[0].AI != 300 {
		t.Fatalf("got %+v", got)
	}
}

// 衝突時は公的値を採用し、AI 値で黙って上書きしない。
func TestMergeCompanyInfoGaps_ConflictKeepsOfficial(t *testing.T) {
	base := &CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone", FoundedYear: 1990}
	ai := &CompanyInfoResult{EmployeeCount: 3000, EmployeeCountBasis: "standalone", FoundedYear: 1950}
	mergeCompanyInfoGaps(base, ai)
	if base.EmployeeCount != 1000 || base.FoundedYear != 1990 {
		t.Fatalf("公的値が上書きされた: %+v", base)
	}
	// 許容差内なら従来どおり AI 値が入る(挙動を変えない)
	base = &CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}
	mergeCompanyInfoGaps(base, &CompanyInfoResult{EmployeeCount: 1050, EmployeeCountBasis: "standalone"})
	if base.EmployeeCount != 1050 {
		t.Fatalf("許容差内は従来どおり: %+v", base)
	}
}
