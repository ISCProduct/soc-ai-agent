package gbizinfo

import (
	"testing"

	"Backend/internal/models"
)

// gBiz再同期は、AIが推定で入れた値を公式値に置き換え、取得元不明の既存値は触らない(SOCAIAGENT-825)。
func TestApplyGBizProfile_ReplacesAIEstimate(t *testing.T) {
	profile := &models.GBizCompanyProfile{Location: "東京都（公式）", EmployeeNumber: 100}
	c := &models.Company{Location: "大阪府", EmployeeCount: 999,
		FieldSources: map[string]string{"location": "ai", "employee_count": "ai"}}
	applyGBizProfile(c, profile)
	if c.Location != "東京都（公式）" || c.EmployeeCount != 100 || c.FieldSources["location"] != "gbizinfo" {
		t.Errorf("AI推定が置き換わっていない: %+v", c)
	}

	legacy := &models.Company{Location: "取得元不明の値"}
	applyGBizProfile(legacy, profile)
	if legacy.Location != "取得元不明の値" {
		t.Errorf("取得元不明の値を上書きした: %q", legacy.Location)
	}
}
