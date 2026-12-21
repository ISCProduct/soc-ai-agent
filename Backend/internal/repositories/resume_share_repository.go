package repositories

import (
	"context"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ResumeShareRepository struct{ db *gorm.DB }

func NewResumeShareRepository(db *gorm.DB) *ResumeShareRepository {
	return &ResumeShareRepository{db: db}
}

func (r *ResumeShareRepository) Documents(ctx context.Context, userID uint) ([]models.ResumeDocument, error) {
	docs := []models.ResumeDocument{}
	err := r.db.WithContext(ctx).Select("id", "original_filename", "created_at").
		Where("user_id = ? AND LOWER(source_type) = 'pdf' AND LOWER(stored_path) LIKE '%.pdf'", userID).
		Order("id DESC").Find(&docs).Error
	return docs, err
}

type ResumeShareSummary struct {
	models.ResumeShare
	CompanyName string `json:"company_name"`
	FileName    string `json:"filename"`
}

func (r *ResumeShareRepository) List(ctx context.Context, userID uint) ([]ResumeShareSummary, error) {
	shares := []ResumeShareSummary{}
	err := r.db.WithContext(ctx).Table("resume_shares AS s").
		Select("s.*, c.name AS company_name, d.original_filename AS file_name").
		Joins("JOIN companies AS c ON c.id = s.company_id").
		Joins("JOIN resume_documents AS d ON d.id = s.resume_document_id AND d.user_id = s.user_id").
		Where("s.user_id = ? AND s.revoked_at IS NULL", userID).Order("s.id DESC").Scan(&shares).Error
	return shares, err
}

func (r *ResumeShareRepository) ActiveStudent(ctx context.Context, userID uint) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND role = 'student' AND is_guest = false AND withdrawn_at IS NULL", userID).Count(&n).Error
	return n > 0, err
}

func visibleResumeStudents(db *gorm.DB, companyID uint) *gorm.DB {
	return scoutVisibleStudentScope(db.Table("users AS u")).
		Where("NOT EXISTS (SELECT 1 FROM scout_company_blocks b WHERE b.user_id = u.id AND b.company_id = ?)", companyID)
}

// VisibleStudent は企業への公開設定と自社へのブロックを含めて判定する。
func (r *ResumeShareRepository) VisibleStudent(ctx context.Context, companyID, userID uint) (bool, error) {
	var n int64
	err := visibleResumeStudents(r.db.WithContext(ctx), companyID).Where("u.id = ?", userID).Count(&n).Error
	return n > 0, err
}

func (r *ResumeShareRepository) Document(ctx context.Context, userID, documentID uint) (models.ResumeDocument, error) {
	var doc models.ResumeDocument
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", documentID, userID).Take(&doc).Error
	return doc, err
}

func (r *ResumeShareRepository) ApplicationStudent(ctx context.Context, companyID, id uint) (uint, error) {
	var app models.UserApplicationStatus
	err := r.db.WithContext(ctx).Select("user_id").
		Where("id = ? AND company_id = ? AND applied_at IS NOT NULL AND status NOT IN ('accepted', 'withdrawn', 'rejected')", id, companyID).Take(&app).Error
	return app.UserID, err
}

// ApplicationStudentForConsent は公開前の不採用を学生へ漏らさずに応募元を照合する。
func (r *ResumeShareRepository) ApplicationStudentForConsent(ctx context.Context, companyID, id uint) (uint, error) {
	var app models.UserApplicationStatus
	err := r.db.WithContext(ctx).Select("user_id").
		Where("id = ? AND company_id = ? AND applied_at IS NOT NULL", id, companyID).
		Where("(status NOT IN ('accepted', 'withdrawn', 'rejected') OR (status = 'rejected' AND result_disclose_at > ?))", time.Now().UTC()).Take(&app).Error
	return app.UserID, err
}

func (r *ResumeShareRepository) AcceptedScoutStudent(ctx context.Context, companyID, id uint) (uint, error) {
	var scout models.Scout
	err := r.db.WithContext(ctx).Select("user_id").
		Where("id = ? AND company_id = ? AND status = ?", id, companyID, models.ScoutStatusAccepted).Take(&scout).Error
	return scout.UserID, err
}

// StudentRelationship は、自社の選考中の応募か承諾済みのスカウトがある学生に限り成立する。
func (r *ResumeShareRepository) StudentRelationship(ctx context.Context, companyID, userID uint) (bool, error) {
	db := r.db.WithContext(ctx)
	app := db.Model(&models.UserApplicationStatus{}).Select("1").
		Where("company_id = ? AND user_id = ? AND applied_at IS NOT NULL AND status NOT IN ('accepted', 'withdrawn', 'rejected')", companyID, userID)
	scout := db.Model(&models.Scout{}).Select("1").
		Where("company_id = ? AND user_id = ? AND status = ?", companyID, userID, models.ScoutStatusAccepted)
	var ok bool
	err := db.Raw("SELECT EXISTS (?) OR EXISTS (?)", app, scout).Scan(&ok).Error
	return ok, err
}

// Create は同じ応募・スカウトの再送で、固定した版と取り消しを上書きしない。
func (r *ResumeShareRepository) Create(ctx context.Context, share models.ResumeShare) (models.ResumeShare, error) {
	db := r.db.WithContext(ctx)
	created := share
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&created).Error; err != nil {
		return models.ResumeShare{}, err
	}
	if share.ApplicationID != nil {
		return r.ForApplication(ctx, share.CompanyID, *share.ApplicationID)
	}
	var result models.ResumeShare
	err := db.Where("company_id = ? AND scout_id = ?", share.CompanyID, *share.ScoutID).Take(&result).Error
	return result, err
}

func (r *ResumeShareRepository) Revoke(ctx context.Context, userID, id uint) error {
	db := r.db.WithContext(ctx).Model(&models.ResumeShare{}).Where("id = ? AND user_id = ?", id, userID)
	res := db.Where("revoked_at IS NULL").Update("revoked_at", time.Now().UTC())
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}
	var share models.ResumeShare
	return r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Take(&share).Error
}

func (r *ResumeShareRepository) ForApplication(ctx context.Context, companyID, id uint) (models.ResumeShare, error) {
	var share models.ResumeShare
	err := r.db.WithContext(ctx).Where("company_id = ? AND application_id = ?", companyID, id).Take(&share).Error
	return share, err
}

func (r *ResumeShareRepository) ForStudent(ctx context.Context, companyID, userID uint) (models.ResumeShare, error) {
	var share models.ResumeShare
	err := r.db.WithContext(ctx).Table("resume_shares AS s").Select("s.*").
		Joins("JOIN scouts AS sc ON sc.id = s.scout_id AND sc.company_id = s.company_id AND sc.user_id = s.user_id").
		Where("s.company_id = ? AND s.user_id = ? AND sc.status = ?", companyID, userID, models.ScoutStatusAccepted).
		Order("s.revoked_at IS NULL DESC, s.id DESC").Take(&share).Error
	return share, err
}

// viewableShare は共有元そのものの関係と現在の公開条件を含めて判定する。
func viewableShare(db *gorm.DB, companyID, id uint) *gorm.DB {
	visible := visibleResumeStudents(db.Session(&gorm.Session{NewDB: true}), companyID).
		Select("u.id")
	return db.Model(&models.ResumeShare{}).
		Where("id = ? AND company_id = ? AND revoked_at IS NULL", id, companyID).
		Where("user_id IN (?)", visible).
		Where(`(
			EXISTS (SELECT 1 FROM user_application_statuses a
				WHERE a.id = resume_shares.application_id AND a.company_id = resume_shares.company_id
				AND a.user_id = resume_shares.user_id AND a.applied_at IS NOT NULL
				AND a.status NOT IN ('accepted', 'withdrawn', 'rejected'))
			OR EXISTS (SELECT 1 FROM scouts sc
				WHERE sc.id = resume_shares.scout_id AND sc.company_id = resume_shares.company_id
				AND sc.user_id = resume_shares.user_id AND sc.status = ?)
		)`, models.ScoutStatusAccepted)
}

// ForView はPDFを開く前にも閲覧できる共有であることを確かめる。
func (r *ResumeShareRepository) ForView(ctx context.Context, companyID, id uint) (models.ResumeShare, error) {
	var share models.ResumeShare
	err := viewableShare(r.db.WithContext(ctx), companyID, id).Take(&share).Error
	return share, err
}

// View は取り消しと競合してもロック取得時点で同意・公開条件が有効な場合だけ、閲覧を記録する。
func (r *ResumeShareRepository) View(ctx context.Context, companyID, companyUserID, id uint) (models.ResumeShare, error) {
	var share models.ResumeShare
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := viewableShare(tx, companyID, id).Clauses(clause.Locking{Strength: "UPDATE"}).
			Take(&share).Error; err != nil {
			return err
		}
		return tx.Create(&models.ResumeShareView{ResumeShareID: id, CompanyUserID: companyUserID, ViewedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		return models.ResumeShare{}, err
	}
	return share, nil
}
