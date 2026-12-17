package company

import (
	"encoding/json"
	"strings"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/companyportal"
)

// SOCAIAGENT-897: 開示していない学生は student_email のキーごと応答に出さない。
func TestToCompanyScoutResponse_student_email(t *testing.T) {
	hidden, _ := json.Marshal(toCompanyScoutResponse(companyportal.CompanyScoutView{
		Scout: models.Scout{ID: 1, Status: models.ScoutStatusAccepted},
	}))
	if strings.Contains(string(hidden), "student_email") {
		t.Fatalf("未開示でキーが出ている: %s", hidden)
	}
	shown, _ := json.Marshal(toCompanyScoutResponse(companyportal.CompanyScoutView{
		Scout:        models.Scout{ID: 2, Status: models.ScoutStatusAccepted},
		StudentEmail: "student-a@example.test",
	}))
	if !strings.Contains(string(shown), `"student_email":"student-a@example.test"`) {
		t.Fatalf("開示済みのメールが出ていない: %s", shown)
	}
}
