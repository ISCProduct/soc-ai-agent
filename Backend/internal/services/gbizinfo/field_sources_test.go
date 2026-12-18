package gbizinfo

import (
	"testing"

	"Backend/internal/companyfetch"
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

// 企業が自社プロフィールで書いた項目は、空欄でも gBiz の値で埋めない（SOCAIAGENT-957）。
func TestApplyGBizProfile_KeepsSelfDeclared(t *testing.T) {
	profile := &models.GBizCompanyProfile{Location: "東京都（公式）", EmployeeNumber: 100}
	c := &models.Company{Location: "", EmployeeCount: 30,
		FieldSources: map[string]string{"location": "company", "employee_count": "company"}}
	applyGBizProfile(c, profile)
	if c.Location != "" || c.EmployeeCount != 30 || c.FieldSources["location"] != "company" || c.FieldSources["employee_count"] != "company" {
		t.Errorf("企業の自己申告を gBiz で書き換えた: %+v", c)
	}
}

// SOCAIAGENT-1002: 求人サイト由来の公式サイトURL（job_site）も gBizINFO の公的な値に置き換える。出所の無い既存の値は守る。
func TestApplyGBizProfile_ReplacesJobSiteURL(t *testing.T) {
	profile := &models.GBizCompanyProfile{CompanyURL: "https://kakuu.example.invalid/"}
	jobSite := &models.Company{WebsiteURL: "https://job.example.invalid/", FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcJobSite}}
	applyGBizProfile(jobSite, profile)
	if jobSite.WebsiteURL != profile.CompanyURL || jobSite.FieldSources[companyfetch.FieldWebsiteURL] != companyfetch.FieldSrcGBiz {
		t.Errorf("求人サイトのURLが公的な値に置き換わらない: %q %v", jobSite.WebsiteURL, jobSite.FieldSources)
	}
	manual := &models.Company{WebsiteURL: "https://manual.example.invalid/"}
	applyGBizProfile(manual, profile)
	if manual.WebsiteURL != "https://manual.example.invalid/" {
		t.Errorf("出所の無い既存の値を置き換えた: %q", manual.WebsiteURL)
	}
}

// 職員が確定保存したURL（manual_confirm）は、管理画面の手入力と同じく gBiz 再同期でも置き換えない。
func TestApplyGBizProfile_KeepsManualConfirmURL(t *testing.T) {
	c := &models.Company{WebsiteURL: "https://confirmed.example.invalid/", FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcManualConfirm}}
	applyGBizProfile(c, &models.GBizCompanyProfile{CompanyURL: "https://kakuu.example.invalid/"})
	if c.WebsiteURL != "https://confirmed.example.invalid/" {
		t.Errorf("確定保存のURLを置き換えた: %q", c.WebsiteURL)
	}
}
