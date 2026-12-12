package admin

import (
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-827: 管理画面から設定できる法人番号は検査用数字が合うものだけ。
func TestMergeCompany_CorporateNumber(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"正しい番号", " 6700012345678 ", "6700012345678", false},
		{"検査用数字が違う", "1700012345678", "", true},
		{"桁が足りない", "670001234567", "", true},
		{"未指定は変更しない", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing := &models.Company{Name: "合成社"}
			err := mergeCompany(existing, &models.Company{CorporateNumber: tt.in})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			if existing.CorporateNumber != tt.want {
				t.Fatalf("CorporateNumber=%q want %q", existing.CorporateNumber, tt.want)
			}
		})
	}
}
