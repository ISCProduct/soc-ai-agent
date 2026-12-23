package user

import (
	"encoding/json"
	"strings"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/companyportal"
)

// SOCAIAGENT-1045: 学生側は公開中の求人名だけを出し、求人のモデルや ID はそのまま返さない。
func TestToStudentScoutItem_JobTitle(t *testing.T) {
	jobID := uint(10)
	tests := []struct {
		name     string
		jobTitle string
		want     string
	}{
		{name: "公開中の求人名は出す", jobTitle: "Webエンジニア", want: `"job_title":"Webエンジニア"`},
		{name: "求人名が無ければキーごと出さない", jobTitle: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := companyportal.StudentScoutView{
				Scout: models.Scout{
					ID: 1, JobPositionID: &jobID,
					JobPosition: &models.CompanyJobPosition{ID: jobID, Title: "下書きの題名", DataStatus: "draft"},
				},
				JobTitle: tt.jobTitle,
			}
			b, err := json.Marshal(toStudentScoutItem(v))
			if err != nil {
				t.Fatal(err)
			}
			s := string(b)
			if tt.want != "" && !strings.Contains(s, tt.want) {
				t.Errorf("%s に %s が無い", s, tt.want)
			}
			if tt.want == "" && strings.Contains(s, "job_title") {
				t.Errorf("求人名が無いのに job_title を出している: %s", s)
			}
			for _, leak := range []string{"下書きの題名", "job_position_id"} {
				if strings.Contains(s, leak) {
					t.Errorf("学生側に %q を出している: %s", leak, s)
				}
			}
		})
	}
}
