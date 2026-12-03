package schoolapproval

import (
	"context"
	"errors"
	"testing"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

type fakeAppRepo struct {
	byID          *models.SchoolCompanyApplication
	listed        []models.SchoolCompanyApplication
	updatedID     uint
	updatedStatus string
	updatedBy     uint
	added         *models.SchoolCompanyApproval
	updateErr     error
}

func (f *fakeAppRepo) ListBySchool(schoolID uint, status string) ([]models.SchoolCompanyApplication, error) {
	return f.listed, nil
}
func (f *fakeAppRepo) FindByID(id uint) (*models.SchoolCompanyApplication, error) {
	return f.byID, nil
}
func (f *fakeAppRepo) UpdateStatus(id uint, status string, reviewedBy uint) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updatedID, f.updatedStatus, f.updatedBy = id, status, reviewedBy
	return nil
}
func (f *fakeAppRepo) Approve(_ context.Context, id, reviewedBy uint, approval *models.SchoolCompanyApproval) error {
	if err := f.UpdateStatus(id, models.SchoolCompanyApplicationApproved, reviewedBy); err != nil {
		return err
	}
	f.added = approval
	return nil
}

func pendingApp() *models.SchoolCompanyApplication {
	return &models.SchoolCompanyApplication{ID: 10, SchoolID: 3, CompanyID: 7, Status: models.SchoolCompanyApplicationPending}
}

func TestApprove_Success(t *testing.T) {
	apps := &fakeAppRepo{byID: pendingApp()}
	svc := NewReviewService(apps)
	got, err := svc.Approve(10, 3, 99)
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if apps.added == nil || apps.added.CompanyID != 7 || apps.added.SchoolID != 3 {
		t.Errorf("approval not written correctly: %+v", apps.added)
	}
	if apps.updatedStatus != models.SchoolCompanyApplicationApproved || apps.updatedBy != 99 {
		t.Errorf("status update wrong: %s by %d", apps.updatedStatus, apps.updatedBy)
	}
	if got.Status != models.SchoolCompanyApplicationApproved {
		t.Errorf("returned status = %s", got.Status)
	}
}

// TestReview_ConcurrentConflict は確認後に別の職員が処理していた場合に ErrNotPending を返すことを検証する。
// ここが崩れると承認と却下が同時に走ったとき後勝ちで上書きされる。
func TestReview_ConcurrentConflict(t *testing.T) {
	tests := []struct {
		name string
		run  func(*ReviewService) error
	}{
		{"approve", func(s *ReviewService) error { _, err := s.Approve(10, 3, 99); return err }},
		{"reject", func(s *ReviewService) error { _, err := s.Reject(10, 3, 99); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps := &fakeAppRepo{byID: pendingApp(), updateErr: repositories.ErrStatusConflict}
			if err := tt.run(NewReviewService(apps)); !errors.Is(err, ErrNotPending) {
				t.Fatalf("err = %v, want ErrNotPending", err)
			}
			if apps.added != nil {
				t.Error("conflict must not add approval")
			}
		})
	}
}

func TestApprove_RepoErrorPassesThrough(t *testing.T) {
	dbErr := errors.New("db down")
	svc := NewReviewService(&fakeAppRepo{byID: pendingApp(), updateErr: dbErr})
	if _, err := svc.Approve(10, 3, 99); !errors.Is(err, dbErr) {
		t.Fatalf("err = %v, want db error", err)
	}
}

// TestApprove_CrossSchool は他校の申請IDを承認できないことを検証する（#1157）。
func TestApprove_CrossSchool(t *testing.T) {
	apps := &fakeAppRepo{byID: &models.SchoolCompanyApplication{ID: 10, SchoolID: 999, CompanyID: 7, Status: "pending"}}
	svc := NewReviewService(apps)
	_, err := svc.Approve(10, 3, 99)
	if !errors.Is(err, ErrApplicationNotFound) {
		t.Fatalf("err = %v, want ErrApplicationNotFound", err)
	}
}

func TestApprove_NotFound(t *testing.T) {
	svc := NewReviewService(&fakeAppRepo{byID: nil})
	_, err := svc.Approve(10, 3, 99)
	if !errors.Is(err, ErrApplicationNotFound) {
		t.Fatalf("err = %v, want ErrApplicationNotFound", err)
	}
}

// TestApprove_AlreadyProcessed は処理済みの再審査を弾くことを検証する。
func TestApprove_AlreadyProcessed(t *testing.T) {
	app := pendingApp()
	app.Status = models.SchoolCompanyApplicationApproved
	svc := NewReviewService(&fakeAppRepo{byID: app})
	_, err := svc.Approve(10, 3, 99)
	if !errors.Is(err, ErrNotPending) {
		t.Fatalf("err = %v, want ErrNotPending", err)
	}
}

func TestReject_Success(t *testing.T) {
	apps := &fakeAppRepo{byID: pendingApp()}
	svc := NewReviewService(apps)
	if _, err := svc.Reject(10, 3, 99); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if apps.updatedStatus != models.SchoolCompanyApplicationRejected {
		t.Errorf("status = %s, want rejected", apps.updatedStatus)
	}
	if apps.added != nil {
		t.Error("reject must not touch approval list")
	}
}
