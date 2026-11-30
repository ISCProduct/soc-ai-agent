package schoolapproval

import (
	"context"
	"errors"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

var (
	// ErrApplicationNotFound は申請が存在しない、または対象校のものでないとき。
	ErrApplicationNotFound = errors.New("掲載申請が見つかりません")
	// ErrNotPending は承認待ち以外を再審査しようとしたとき。
	ErrNotPending = errors.New("この申請は既に処理済みです")
)

// applicationRepo は掲載申請の読み書き。
type applicationRepo interface {
	ListBySchool(schoolID uint, status string) ([]models.SchoolCompanyApplication, error)
	FindByID(id uint) (*models.SchoolCompanyApplication, error)
	UpdateStatus(id uint, status string, reviewedBy uint) error
	Approve(ctx context.Context, id, reviewedBy uint, approval *models.SchoolCompanyApproval) error
}

// ReviewService はキャリア担当による掲載申請の審査（#1507）。
type ReviewService struct {
	apps applicationRepo
}

func NewReviewService(apps applicationRepo) *ReviewService {
	return &ReviewService{apps: apps}
}

// List は学校の申請一覧を返す。status が空なら全件。
func (s *ReviewService) List(schoolID uint, status string) ([]models.SchoolCompanyApplication, error) {
	return s.apps.ListBySchool(schoolID, status)
}

// findScoped は申請を取得し、対象校のものか確認する。
//
// 他校の申請IDを渡されても触れないよう schoolID で照合する。存在しない場合と
// 他校の場合を同じ ErrApplicationNotFound にして、IDの存在を漏らさない。
func (s *ReviewService) findScoped(appID, schoolID uint) (*models.SchoolCompanyApplication, error) {
	app, err := s.apps.FindByID(appID)
	if err != nil {
		return nil, err
	}
	if app == nil || app.SchoolID != schoolID {
		return nil, ErrApplicationNotFound
	}
	return app, nil
}

// Approve は申請を承認し、承認済み企業リストに追加する。
//
// 状態の更新とリストへの追加は repo 側で1つのトランザクションにまとめる。
// 別の人が先に承認・却下していたら ErrNotPending を返し、どちらも書かない。
func (s *ReviewService) Approve(appID, schoolID, reviewerID uint) (*models.SchoolCompanyApplication, error) {
	app, err := s.findScoped(appID, schoolID)
	if err != nil {
		return nil, err
	}
	if !app.IsPending() {
		return nil, ErrNotPending
	}
	approval := &models.SchoolCompanyApproval{SchoolID: schoolID, CompanyID: app.CompanyID}
	if err := s.apps.Approve(context.Background(), appID, reviewerID, approval); err != nil {
		return nil, mapConflict(err)
	}
	app.Status = models.SchoolCompanyApplicationApproved
	app.ReviewedBy = &reviewerID
	return app, nil
}

// Reject は申請を却下する。承認済みリストには触れない。
func (s *ReviewService) Reject(appID, schoolID, reviewerID uint) (*models.SchoolCompanyApplication, error) {
	app, err := s.findScoped(appID, schoolID)
	if err != nil {
		return nil, err
	}
	if !app.IsPending() {
		return nil, ErrNotPending
	}
	if err := s.apps.UpdateStatus(appID, models.SchoolCompanyApplicationRejected, reviewerID); err != nil {
		return nil, mapConflict(err)
	}
	app.Status = models.SchoolCompanyApplicationRejected
	app.ReviewedBy = &reviewerID
	return app, nil
}

// mapConflict は確認後に別の人が処理していた場合を ErrNotPending にそろえる。
func mapConflict(err error) error {
	if errors.Is(err, repositories.ErrStatusConflict) {
		return ErrNotPending
	}
	return err
}
