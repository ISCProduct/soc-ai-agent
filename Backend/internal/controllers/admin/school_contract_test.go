package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"

	"github.com/stretchr/testify/mock"
)

// SOCAIAGENT-989: PUT /api/admin/schools/:id でメールのドメインと契約を保存する（権限はルートの platform 専用）。

// schoolSaveRepo は学校 id=3（学園7・契約 pro）を保存先に持つ。確認で拒否されたら saved は nil のまま。
type schoolSaveRepo struct {
	repository.OrganizationRepository
	saved *models.School
	// others は保存の確認に渡す、ほかの学校（ドメインを設定したもの）
	others []models.School
}

func (r *schoolSaveRepo) UpdateSchoolLocked(_ context.Context, id uint,
	apply func(*models.School, []models.Organization, []models.School) error) (*models.School, error) {
	pro := "pro"
	sc := &models.School{ID: id, OrganizationID: 7, Name: "学校", Plan: &pro}
	if err := apply(sc, nil, r.others); err != nil {
		return nil, err
	}
	r.saved = sc
	return sc, nil
}

func newContractCtrl() (*admincontrollers.AdminSchoolController, *mocks.SchoolRepositoryMock, *schoolSaveRepo) {
	orgRepo := &schoolSaveRepo{}
	schoolRepo := &mocks.SchoolRepositoryMock{}
	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(schoolRepo, nil))
	ctrl.SetOrganizationService(organization.NewOrganizationService(orgRepo))
	return ctrl, schoolRepo, orgRepo
}

func TestAdminSchoolController_Update_Contract(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode int
		others   []models.School
		check    func(t *testing.T, saved *models.School)
	}{
		{
			name: "メールのドメインとプラン・期間を保存する", wantCode: http.StatusOK,
			body: `{"email_domains":["A1.Example.ac.jp"],"plan":"standard","contract_start_date":"2027-04-01","contract_end_date":"2028-03-31"}`,
			check: func(t *testing.T, s *models.School) {
				if s.EmailDomains != "a1.example.ac.jp" || s.Plan == nil || *s.Plan != "standard" ||
					s.ContractStartDate == nil || s.ContractEndDate == nil {
					t.Errorf("saved = %+v", s)
				}
			},
		},
		{
			name: "plan が null なら学園の契約を引き継ぐ状態に戻す", wantCode: http.StatusOK, body: `{"plan":null}`,
			check: func(t *testing.T, s *models.School) {
				if s.Plan != nil {
					t.Errorf("plan = %v, want nil", *s.Plan)
				}
			},
		},
		{
			name: "plan が空文字でも戻せる", wantCode: http.StatusOK, body: `{"plan":""}`,
			check: func(t *testing.T, s *models.School) {
				if s.Plan != nil {
					t.Errorf("plan = %v, want nil", *s.Plan)
				}
			},
		},
		{
			name: "送らなかった項目は変えない", wantCode: http.StatusOK, body: `{"contract_end_date":"2028-03-31"}`,
			check: func(t *testing.T, s *models.School) {
				if s.Plan == nil || *s.Plan != "pro" {
					t.Errorf("plan = %v, want pro のまま", s.Plan)
				}
			},
		},
		{name: "別の学園の学校と重なるドメインは 409", wantCode: http.StatusConflict, body: `{"email_domains":["a1.example.ac.jp"]}`, others: []models.School{{ID: 9, OrganizationID: 8, EmailDomains: "a1.example.ac.jp"}}},
		{name: "同じ学園の学校と重なるドメインは保存できる", wantCode: http.StatusOK, body: `{"email_domains":["a1.example.ac.jp"]}`, others: []models.School{{ID: 9, OrganizationID: 7, EmailDomains: "a1.example.ac.jp"}}},
		{name: "不正なプランは 400", wantCode: http.StatusBadRequest, body: `{"plan":"enterprise"}`},
		{name: "不正な日付は 400", wantCode: http.StatusBadRequest, body: `{"contract_end_date":"2028/03/31"}`},
		{name: "終了日が開始日より前は 400", wantCode: http.StatusBadRequest, body: `{"contract_start_date":"2028-04-01","contract_end_date":"2028-03-31"}`},
		{name: "ドメインの形が不正は 400", wantCode: http.StatusBadRequest, body: `{"email_domains":["a@b"]}`},
		{name: "plan が文字列でない", wantCode: http.StatusBadRequest, body: `{"plan":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl, _, repo := newContractCtrl()
			repo.others = tc.others
			ctx, _ := newSchoolJSONCtx(http.MethodPut, "/api/admin/schools/3", tc.body, "3")
			testsupport.AssertStatus(t, ctrl.Update, ctx, tc.wantCode)
			if tc.check != nil {
				if repo.saved == nil {
					t.Fatal("保存されていない")
				}
				tc.check(t, repo.saved)
			}
		})
	}
}

// 契約だけを変えるときは、名前の保存（学校の読み込み）に触れない。
func TestAdminSchoolController_Update_ContractDoesNotTouchName(t *testing.T) {
	ctrl, schoolRepo, _ := newContractCtrl()
	ctx, _ := newSchoolJSONCtx(http.MethodPut, "/api/admin/schools/3", `{"plan":"pro"}`, "3")
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusOK)
	schoolRepo.AssertNotCalled(t, "FindByID", mock.Anything)
}

// 学校の応答にメールのドメインと契約の4項目が入る。
func TestSchool_MarshalJSON_ContractFields(t *testing.T) {
	std := "standard"
	start := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	b, err := json.Marshal(models.School{ID: 1, Name: "学校", EmailDomains: "a1.example.ac.jp,gn.a1.example.ac.jp", Plan: &std, ContractStartDate: &start})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	domains, _ := got["email_domains"].([]any)
	if len(domains) != 2 || got["plan"] != "standard" || got["contract_start_date"] != "2027-04-01" || got["contract_end_date"] != nil {
		t.Errorf("json = %s", strings.TrimSpace(string(b)))
	}
	// 未設定は空配列・null（学園を引き継ぐ）
	b, _ = json.Marshal(models.School{ID: 2})
	got = map[string]any{}
	_ = json.Unmarshal(b, &got)
	if d, ok := got["email_domains"].([]any); !ok || len(d) != 0 || got["plan"] != nil {
		t.Errorf("未設定の json = %s", string(b))
	}
}

// 名前と契約を同時に送って名前が重複するときは、契約を保存しない（契約だけ保存された状態にしない）。
func TestAdminSchoolController_Update_NameConflictDoesNotSaveContract(t *testing.T) {
	ctrl, schoolRepo, repo := newContractCtrl()
	schoolRepo.On("FindByID", uint(3)).Return(&models.School{ID: 3, OrganizationID: 7, Name: "学校"}, nil)
	schoolRepo.On("ListNamesByOrganization", uint(7)).Return([]models.School{{ID: 3, Name: "学校"}, {ID: 4, Name: "別の学校"}}, nil)
	ctx, _ := newSchoolJSONCtx(http.MethodPut, "/api/admin/schools/3", `{"name":"別の学校","plan":"standard"}`, "3")
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusConflict)
	if repo.saved != nil {
		t.Fatalf("名前が通らないのに契約が保存された: %+v", repo.saved)
	}
}
