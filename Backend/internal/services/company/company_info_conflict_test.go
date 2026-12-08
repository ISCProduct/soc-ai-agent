package company

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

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
		{"連結と単体で数字が離れても食い違いとして検知", CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, CompanyInfoResult{EmployeeCount: 5000, EmployeeCountBasis: "consolidated"}, []string{FieldEmployeeCount}},
		{"AIの定義が空でも比べる", CompanyInfoResult{EmployeeCount: 1000}, CompanyInfoResult{EmployeeCount: 5000}, []string{FieldEmployeeCount}},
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

// basis が違う/不明でも basis を取り違えず、そのまま返す(連結と決め打ちしない)。
func TestDetectConflicts_Basis(t *testing.T) {
	got := DetectConflicts(&CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, &CompanyInfoResult{EmployeeCount: 5000})
	if len(got) != 1 || got[0].OfficialBasis != "standalone" || got[0].AIBasis != "" {
		t.Fatalf("got %+v", got)
	}
	got = DetectConflicts(&CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: "standalone"}, &CompanyInfoResult{EmployeeCount: 5000, EmployeeCountBasis: "consolidated"})
	if len(got) != 1 || got[0].OfficialBasis != "standalone" || got[0].AIBasis != "consolidated" {
		t.Fatalf("got %+v", got)
	}
}

func TestLogConflicts_IncludesRatioAndBasis(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	logConflicts(7, DetectConflicts(&CompanyInfoResult{EmployeeCount: 200, EmployeeCountBasis: "standalone"}, &CompanyInfoResult{EmployeeCount: 300, EmployeeCountBasis: "consolidated"}))
	out := buf.String()
	for _, w := range []string{"diff_ratio=0.5", "official_basis=standalone", "ai_basis=consolidated", "company_id=7"} {
		if !strings.Contains(out, w) {
			t.Errorf("ログに %q が無い: %s", w, out)
		}
	}
}

// gBiz の従業員数は、許容差内でも basis が違っても AI 値で上書きしない。
func TestMergeCompanyInfoGaps_ConflictKeepsOfficial(t *testing.T) {
	tests := []struct {
		name, baseBasis, aiBasis string
		ai                       int
	}{
		{"食い違い(同定義)", "standalone", "standalone", 3000},
		{"許容差内", "standalone", "standalone", 1050},
		{"定義違い", "standalone", "consolidated", 5000},
		{"AIの定義なし", "standalone", "", 5000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := &CompanyInfoResult{EmployeeCount: 1000, EmployeeCountBasis: tt.baseBasis}
			mergeCompanyInfoGaps(base, &CompanyInfoResult{EmployeeCount: tt.ai, EmployeeCountBasis: tt.aiBasis})
			if base.EmployeeCount != 1000 || base.EmployeeCountBasis != tt.baseBasis {
				t.Fatalf("公的値が上書きされた: %+v", base)
			}
		})
	}
	// 設立年は既存どおり空欄補完のみ
	base := &CompanyInfoResult{FoundedYear: 1990}
	mergeCompanyInfoGaps(base, &CompanyInfoResult{FoundedYear: 1950})
	if base.FoundedYear != 1990 {
		t.Fatalf("設立年が上書きされた: %+v", base)
	}
}
