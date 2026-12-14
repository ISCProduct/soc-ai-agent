package school_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/school"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/mock"
)

// SOCAIAGENT-984: 学校の名前の更新・登録の検証と、DB エラーの 4xx 化。

var (
	errDuplicate = &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}
	errNoOrgFK   = &mysql.MySQLError{Number: 1452, Message: "Cannot add or update a child row"}
)

// allowOrganizationLock は学園のロック（モックでは fn をそのまま呼ぶ）と、学園の学校名の一覧を許す。
func allowOrganizationLock(repo *mocks.SchoolRepositoryMock, names []models.School) {
	repo.On("WithOrganizationLock", mock.Anything).Return(nil).Maybe()
	repo.On("ListNamesByOrganization", mock.Anything).Return(names, nil).Maybe()
}

func TestSchoolService_UpdateName(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		found     *models.School
		updateErr error
		wantErr   error
		wantName  string
	}{
		{name: "前後の空白を除いて保存する", input: "  新しい学校  ", found: &models.School{ID: 3, OrganizationID: 7, Name: "旧"}, wantName: "新しい学校"},
		{name: "255文字は通す", input: strings.Repeat("あ", 255), found: &models.School{ID: 3, OrganizationID: 7}, wantName: strings.Repeat("あ", 255)},
		{name: "空は必須エラー", input: "", wantErr: school.ErrSchoolNameRequired},
		{name: "空白のみは必須エラー", input: " 　\t", wantErr: school.ErrSchoolNameRequired},
		{name: "256文字は長すぎ", input: strings.Repeat("あ", 256), wantErr: school.ErrSchoolNameTooLong},
		{name: "学校が無い", input: "名前", found: nil, wantErr: school.ErrSchoolNotFound},
		{name: "同じ学園に同名校", input: "名前", found: &models.School{ID: 3, OrganizationID: 7}, updateErr: errDuplicate, wantErr: school.ErrSchoolNameDuplicate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			repo.On("FindByID", uint(3)).Return(tc.found, nil).Maybe()
			repo.On("Update", mock.Anything).Return(tc.updateErr).Maybe()
			allowOrganizationLock(repo, nil)
			svc := school.NewSchoolService(repo, nil)

			got, err := svc.UpdateName(context.Background(), 3, tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != tc.wantName || got.OrganizationID != 7 {
				t.Fatalf("got name=%q org=%d, want name=%q org=7", got.Name, got.OrganizationID, tc.wantName)
			}
			repo.AssertCalled(t, "Update", mock.MatchedBy(func(s *models.School) bool { return s.Name == tc.wantName }))
		})
	}
}

func TestSchoolService_Create_Errors(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		createErr error
		wantErr   error
	}{
		{name: "存在しない学園は外部キー違反を学園なしに変換", input: "学校", createErr: errNoOrgFK, wantErr: school.ErrOrganizationNotFound},
		{name: "同じ学園に同名校", input: "学校", createErr: errDuplicate, wantErr: school.ErrSchoolNameDuplicate},
		{name: "256文字は長すぎ", input: strings.Repeat("a", 256), wantErr: school.ErrSchoolNameTooLong},
		{name: "空白のみは必須エラー", input: "  ", wantErr: school.ErrSchoolNameRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			repo.On("Create", mock.Anything).Return(tc.createErr).Maybe()
			allowOrganizationLock(repo, nil)
			svc := school.NewSchoolService(repo, nil)
			if _, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: tc.input}); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestSchoolService_List_FiltersByOrganization(t *testing.T) {
	db, sqlMock := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)
	orgID := uint(7)

	sqlMock.ExpectQuery("SELECT count\\(\\*\\) FROM `schools` WHERE organization_id = \\?").
		WithArgs(orgID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	sqlMock.ExpectQuery("SELECT \\* FROM `schools` WHERE organization_id = \\? ORDER BY id ASC LIMIT \\?").
		WithArgs(orgID, 25).
		WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "name", "status"}).AddRow(3, 7, "学校", "active"))

	schools, total, err := svc.List(&orgID, 25, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 1 || len(schools) != 1 || schools[0].OrganizationID != 7 {
		t.Fatalf("got total=%d schools=%v", total, schools)
	}
	if err := sqlMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

// D6: 正規化（util.NormalizeSchoolName）して同じ学園内で比べ、同じなら重複にする。
// DB の一意制約は完全一致しか見ないため、空白違いなどの同名校をここで止める。
func TestSchoolService_NormalizedDuplicate(t *testing.T) {
	existing := []models.School{
		{ID: 3, OrganizationID: 7, Name: "情報科学 専門学校"},
		{ID: 4, OrganizationID: 7, Name: "横浜デジタルアーツ専門学校"},
	}
	cases := []struct {
		name    string
		run     func(svc *school.SchoolService) error
		wantErr error
	}{
		{name: "登録: 空白だけ違う名前は重複", wantErr: school.ErrSchoolNameDuplicate, run: func(svc *school.SchoolService) error {
			_, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "情報科学専門学校"})
			return err
		}},
		{name: "登録: 学校法人を付けても重複", wantErr: school.ErrSchoolNameDuplicate, run: func(svc *school.SchoolService) error {
			_, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "学校法人横浜デジタルアーツ専門学校"})
			return err
		}},
		{name: "登録: 別の名前は通る", run: func(svc *school.SchoolService) error {
			_, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "新しい専門学校"})
			return err
		}},
		{name: "名前変更: 他の学校と正規化して同じなら重複", wantErr: school.ErrSchoolNameDuplicate, run: func(svc *school.SchoolService) error {
			_, err := svc.UpdateName(context.Background(), 4, "情報科学　専門学校")
			return err
		}},
		{name: "名前変更: 自分自身の表記ゆれは通る", run: func(svc *school.SchoolService) error {
			_, err := svc.UpdateName(context.Background(), 3, "情報科学専門学校")
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.SchoolRepositoryMock{}
			allowOrganizationLock(repo, existing)
			repo.On("FindByID", uint(3)).Return(&models.School{ID: 3, OrganizationID: 7, Name: existing[0].Name}, nil).Maybe()
			repo.On("FindByID", uint(4)).Return(&models.School{ID: 4, OrganizationID: 7, Name: existing[1].Name}, nil).Maybe()
			repo.On("Create", mock.Anything).Return(nil).Maybe()
			repo.On("Update", mock.Anything).Return(nil).Maybe()
			err := tc.run(school.NewSchoolService(repo, nil))
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				repo.AssertNotCalled(t, "Create", mock.Anything)
				repo.AssertNotCalled(t, "Update", mock.Anything)
			}
		})
	}
}

// D3: 一覧の各学校に SAML の状態を付ける。設定の無い学校は disabled。
// 学校ごとに引かず（N+1 にせず）、1回の IN で取る。想定外のクエリが来ると sqlmock が失敗する。
func TestSchoolService_ListWithSAMLStatus_NoNPlusOne(t *testing.T) {
	db, sqlMock := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)
	orgID := uint(7)

	sqlMock.ExpectQuery("SELECT count\\(\\*\\) FROM `schools` WHERE organization_id = \\?").
		WithArgs(orgID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	sqlMock.ExpectQuery("SELECT \\* FROM `schools` WHERE organization_id = \\?").
		WithArgs(orgID, 100).
		WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "name", "status"}).
			AddRow(3, 7, "A校", "active").AddRow(4, 7, "B校", "active").AddRow(5, 7, "C校", "active"))
	sqlMock.ExpectQuery("SELECT `school_id`,`status` FROM `school_saml_configs` WHERE school_id IN \\(\\?,\\?,\\?\\)").
		WithArgs(uint(3), uint(4), uint(5)).
		WillReturnRows(sqlmock.NewRows([]string{"school_id", "status"}).AddRow(3, "testing").AddRow(5, "enabled"))

	items, total, err := svc.ListWithSAMLStatus(context.Background(), &orgID, 100, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(items))
	}
	want := map[uint]string{3: "testing", 4: "disabled", 5: "enabled"}
	for _, it := range items {
		if it.SAMLStatus != want[it.ID] {
			t.Errorf("school %d saml_status = %q, want %q", it.ID, it.SAMLStatus, want[it.ID])
		}
	}
	if err := sqlMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

func TestSchoolService_ListWithSAMLStatus_EmptySkipsLookup(t *testing.T) {
	db, sqlMock := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)
	sqlMock.ExpectQuery("SELECT count\\(\\*\\) FROM `schools`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	sqlMock.ExpectQuery("SELECT \\* FROM `schools`").WillReturnRows(sqlmock.NewRows([]string{"id"}))

	items, _, err := svc.ListWithSAMLStatus(context.Background(), nil, 25, 0)
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if err := sqlMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}
