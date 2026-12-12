package admin

import (
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

// 管理者が値を変えた項目は取得元を消し、手入力として扱う（SOCAIAGENT-825）。
// 取得元が ai のまま残ると、次の gBiz 同期で手修正が公式値に戻る。合成データのみ。
func TestMergeCompany_ClearsFieldSourceOnManualEdit(t *testing.T) {
	tests := []struct {
		name    string
		payload models.Company
		wantEmp string
		wantLoc string
	}{
		{"従業員数を変えた -> 取得元を消す", models.Company{EmployeeCount: 321}, "", companyfetch.FieldSrcGBiz},
		{"同じ値を送り直しただけ -> 取得元を残す", models.Company{EmployeeCount: 999, Location: "東京都"}, companyfetch.FieldSrcAI, companyfetch.FieldSrcGBiz},
		{"所在地を変えた -> 所在地の取得元だけ消す", models.Company{Location: "大阪府"}, companyfetch.FieldSrcAI, ""},
		{"送られていない項目 -> 取得元を残す", models.Company{Name: "テスト株式会社"}, companyfetch.FieldSrcAI, companyfetch.FieldSrcGBiz},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing := models.Company{EmployeeCount: 999, Location: "東京都", FieldSources: map[string]string{
				companyfetch.FieldEmployeeCount: companyfetch.FieldSrcAI,
				companyfetch.FieldLocation:      companyfetch.FieldSrcGBiz,
			}}
			if err := mergeCompany(&existing, &tt.payload); err != nil {
				t.Fatal(err)
			}
			if got := existing.FieldSources[companyfetch.FieldEmployeeCount]; got != tt.wantEmp {
				t.Errorf("従業員数の取得元 = %q, want %q", got, tt.wantEmp)
			}
			if got := existing.FieldSources[companyfetch.FieldLocation]; got != tt.wantLoc {
				t.Errorf("所在地の取得元 = %q, want %q", got, tt.wantLoc)
			}
		})
	}
}
