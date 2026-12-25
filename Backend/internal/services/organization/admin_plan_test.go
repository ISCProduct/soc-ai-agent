package organization_test

import (
	"testing"

	"Backend/internal/entitlement"
	"Backend/internal/models"
	"Backend/internal/services/organization"
)

// 先生・職員のプランは担当校のうち最も高い有効なプラン。担当校が0件は学園の契約（SOCAIAGENT-989）。
func TestAdminPlan(t *testing.T) {
	str := func(s string) *string { return &s }
	org := &models.Organization{ID: 1, Plan: "free"}
	proOrg := &models.Organization{ID: 1, Plan: "pro"}
	tests := []struct {
		name    string
		org     *models.Organization
		schools []models.School
		want    entitlement.PlanID
	}{
		{"担当校が0件は学園の契約", proOrg, nil, entitlement.PlanPro},
		{"担当校の1つだけ契約", org, []models.School{{ID: 1, OrganizationID: 1}, {ID: 2, OrganizationID: 1, Plan: str("standard")}}, entitlement.PlanStandard},
		{"最も高いプラン", org, []models.School{{ID: 1, OrganizationID: 1, Plan: str("standard")}, {ID: 2, OrganizationID: 1, Plan: str("pro")}}, entitlement.PlanPro},
		{"最も高いプランが先頭でも最大を返す", org, []models.School{{ID: 1, OrganizationID: 1, Plan: str("pro")}, {ID: 2, OrganizationID: 1, Plan: str("standard")}, {ID: 3, OrganizationID: 1}}, entitlement.PlanPro},
		{"契約の無い担当校は学園を継承", proOrg, []models.School{{ID: 1, OrganizationID: 1}}, entitlement.PlanPro},
		{"どれも契約なしは free", org, []models.School{{ID: 1, OrganizationID: 1}}, entitlement.PlanFree},
		{"学園をまたぐ担当校は数えない", org, []models.School{{ID: 9, OrganizationID: 2, Plan: str("pro")}}, entitlement.PlanFree},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := organization.AdminPlan(tt.org, tt.schools); got != tt.want {
				t.Errorf("AdminPlan = %s, want %s", got, tt.want)
			}
		})
	}
}
