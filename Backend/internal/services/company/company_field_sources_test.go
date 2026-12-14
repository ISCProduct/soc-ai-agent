package company

import (
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

// フィールド→許可ソース表に従うこと(SOCAIAGENT-825)。合成データのみ。
func TestMergeCompanyInfoFrom_FieldSources(t *testing.T) {
	gbiz := map[string]string{companyfetch.FieldEmployeeCount: companyfetch.FieldSrcGBiz}
	tests := []struct {
		name     string
		base, in CompanyInfoResult
		src      string
		check    func(t *testing.T, got CompanyInfoResult)
	}{
		{
			name: "gBiz値あり+AI値あり -> gBiz",
			base: CompanyInfoResult{EmployeeCount: 100, EmployeeCountBasis: "standalone", FieldSources: gbiz},
			in:   CompanyInfoResult{EmployeeCount: 999, EmployeeCountBasis: "consolidated"},
			src:  companyfetch.FieldSrcAI,
			check: func(t *testing.T, g CompanyInfoResult) {
				if g.EmployeeCount != 100 || g.FieldSources[companyfetch.FieldEmployeeCount] != companyfetch.FieldSrcGBiz {
					t.Errorf("gBiz値が落ちた: %+v", g)
				}
			},
		},
		{
			name: "gBiz空+AI -> AIを推定として採用し印を残す",
			base: CompanyInfoResult{},
			in:   CompanyInfoResult{Culture: "フラット", EmployeeCount: 50},
			src:  companyfetch.FieldSrcAI,
			check: func(t *testing.T, g CompanyInfoResult) {
				if g.Culture != "フラット" || g.EmployeeCount != 50 ||
					g.FieldSources[companyfetch.FieldCulture] != companyfetch.FieldSrcAI ||
					g.FieldSources[companyfetch.FieldEmployeeCount] != companyfetch.FieldSrcAI {
					t.Errorf("AI推定の印が無い: %+v", g)
				}
			},
		},
		{
			name: "所在地はgBiz空でもAIで入れない",
			base: CompanyInfoResult{},
			in:   CompanyInfoResult{Location: "AI推定の住所"},
			src:  companyfetch.FieldSrcAI,
			check: func(t *testing.T, g CompanyInfoResult) {
				if g.Location != "" || g.FieldSources[companyfetch.FieldLocation] != "" {
					t.Errorf("所在地がAIで入った: %+v", g)
				}
			},
		},
		{
			name: "所在地はgBiz値をAIで上書きしない",
			base: CompanyInfoResult{Location: "東京都（公式）"},
			in:   CompanyInfoResult{Location: "大阪府"},
			src:  companyfetch.FieldSrcAI,
			check: func(t *testing.T, g CompanyInfoResult) {
				if g.Location != "東京都（公式）" {
					t.Errorf("所在地が上書きされた: %q", g.Location)
				}
			},
		},
		{
			name: "公式サイト由来の社風は website と記録",
			base: CompanyInfoResult{},
			in:   CompanyInfoResult{Culture: "挑戦"},
			src:  companyfetch.FieldSrcSite,
			check: func(t *testing.T, g CompanyInfoResult) {
				if g.FieldSources[companyfetch.FieldCulture] != companyfetch.FieldSrcSite {
					t.Errorf("取得元が違う: %+v", g.FieldSources)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mergeCompanyInfoFrom(&tt.base, &tt.in, tt.src)
			tt.check(t, tt.base)
		})
	}
}

// 保存時も同じ表で守る。gBiz再同期後の公式値を AI-only の再取得が壊さない。
func TestApplyCompanyInfoResult_ProtectsOfficial(t *testing.T) {
	tests := []struct {
		name         string
		company      models.Company
		result       CompanyInfoResult
		wantLocation string
		wantEmp      int
		wantEmpSrc   string
	}{
		{
			name:         "AIの所在地・従業員数はgBiz由来を上書きしない",
			company:      models.Company{Location: "東京都", EmployeeCount: 100, FieldSources: map[string]string{"location": "gbizinfo", "employee_count": "gbizinfo"}},
			result:       CompanyInfoResult{Location: "大阪府", EmployeeCount: 999, FieldSources: map[string]string{"location": "ai", "employee_count": "ai"}},
			wantLocation: "東京都", wantEmp: 100, wantEmpSrc: "gbizinfo",
		},
		{
			name:         "所在地が空でもAIは入れない。従業員数はAI推定として入る",
			company:      models.Company{},
			result:       CompanyInfoResult{Location: "大阪府", EmployeeCount: 50, FieldSources: map[string]string{"location": "ai", "employee_count": "ai"}},
			wantLocation: "", wantEmp: 50, wantEmpSrc: "ai",
		},
		{
			name:         "gBiz由来の結果はAI推定を置き換える",
			company:      models.Company{EmployeeCount: 50, FieldSources: map[string]string{"employee_count": "ai"}},
			result:       CompanyInfoResult{EmployeeCount: 100, FieldSources: map[string]string{"employee_count": "gbizinfo"}},
			wantLocation: "", wantEmp: 100, wantEmpSrc: "gbizinfo",
		},
		{
			// マージの「既にある値を AI で上書きしない」、gBiz 再同期の「取得元が無い既存値は残す」と揃える。
			name:         "取得元が無い既存の従業員数はAIで上書きしない",
			company:      models.Company{EmployeeCount: 100},
			result:       CompanyInfoResult{EmployeeCount: 999, FieldSources: map[string]string{"employee_count": "ai"}},
			wantLocation: "", wantEmp: 100, wantEmpSrc: "",
		},
		{
			name:         "取得元が無い既存の従業員数はgBiz由来の結果でも上書きしない",
			company:      models.Company{EmployeeCount: 100},
			result:       CompanyInfoResult{EmployeeCount: 999, FieldSources: map[string]string{"employee_count": "gbizinfo"}},
			wantLocation: "", wantEmp: 100, wantEmpSrc: "",
		},
		{
			name:         "取得元が無い既存の所在地は取得元不明の結果なら従来どおり置き換える",
			company:      models.Company{Location: "東京都"},
			result:       CompanyInfoResult{Location: "東京都千代田区"},
			wantLocation: "東京都千代田区", wantEmp: 0, wantEmpSrc: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			applyCompanyInfoResult(&tt.company, &tt.result)
			if tt.company.Location != tt.wantLocation || tt.company.EmployeeCount != tt.wantEmp ||
				tt.company.FieldSources["employee_count"] != tt.wantEmpSrc {
				t.Errorf("got loc=%q emp=%d src=%v", tt.company.Location, tt.company.EmployeeCount, tt.company.FieldSources)
			}
		})
	}
}
