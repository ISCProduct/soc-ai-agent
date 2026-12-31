package interview

import (
	"encoding/json"
	"testing"

	"Backend/internal/models"
)

func TestToSessionResponse_CompanyNameAndPosition(t *testing.T) {
	tests := []struct {
		name         string
		company, pos string
	}{
		{"企業と職種あり", "テスト株式会社", "バックエンドエンジニア"},
		{"未指定は空文字で返る", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := toSessionResponse(&models.InterviewSession{CompanyName: tt.company, Position: tt.pos})
			b, err := json.Marshal(resp)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			if got["company_name"] != tt.company || got["position"] != tt.pos {
				t.Errorf("company_name=%v position=%v", got["company_name"], got["position"])
			}
		})
	}
}
