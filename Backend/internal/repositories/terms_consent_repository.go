package repositories

import (
	"Backend/internal/models"
	"Backend/internal/terms"
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TermsConsentRepository struct{ db *gorm.DB }

func NewTermsConsentRepository(db *gorm.DB) *TermsConsentRepository {
	return &TermsConsentRepository{db: db}
}

var ErrTermsSubjectIneligible = errors.New("利用規約への同意の対象となるアカウントではありません")

func (r *TermsConsentRepository) NeedsConsent(ctx context.Context, subject string, id uint, versions terms.Versions, reconsent bool) (bool, error) {
	db := r.db.WithContext(ctx)
	if subject == models.TermsSubjectUser {
		eligibleStudents := termsStudent(db, id)
		if !reconsent {
			eligibleStudents = eligibleStudents.Where("terms_initial_pending = ?", true)
		}
		var eligible int64
		if err := eligibleStudents.Count(&eligible).Error; err != nil || eligible == 0 {
			return false, err
		}
	} else if !reconsent {
		return false, nil
	}
	var count int64
	err := db.Model(&models.TermsConsent{}).
		Where("subject_type = ? AND subject_id = ?", subject, id).
		Where("((document_type = 'terms' AND version = ?) OR (document_type = 'privacy' AND version = ?))", versions.Terms, versions.Privacy).
		Count(&count).Error
	return count != 2, err
}

func (r *TermsConsentRepository) Record(ctx context.Context, subject string, id uint, versions terms.Versions) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 退会・無効化と競合しても、主体が有効である間だけ同意を記録する。
		lock := clause.Locking{Strength: "UPDATE"}
		var err error
		if subject == models.TermsSubjectUser {
			var user models.User
			err = termsStudent(tx, id).Clauses(lock).Select("id").Take(&user).Error
		} else {
			var user models.CompanyUser
			err = tx.Clauses(lock).Select("id").Where("id = ? AND disabled_at IS NULL AND password <> ''", id).Take(&user).Error
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTermsSubjectIneligible
		}
		if err != nil {
			return err
		}
		if err := appendTermsConsent(tx, subject, id, versions); err != nil {
			return err
		}
		if subject == models.TermsSubjectUser {
			return tx.Model(&models.User{}).Where("id = ? AND terms_initial_pending = ?", id, true).
				UpdateColumn("terms_initial_pending", false).Error
		}
		return nil
	})
}

func termsStudent(db *gorm.DB, id uint) *gorm.DB {
	return db.Model(&models.User{}).
		Where("id = ? AND role = ? AND is_admin = ? AND is_guest = ? AND withdrawn_at IS NULL", id, models.UserRoleStudent, false, false)
}

func appendTermsConsent(tx *gorm.DB, subject string, id uint, versions terms.Versions) error {
	if versions.Terms == "" {
		return nil
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	events := []models.TermsConsent{
		{SubjectType: subject, SubjectID: id, DocumentType: "terms", Version: versions.Terms, ConsentedAt: now},
		{SubjectType: subject, SubjectID: id, DocumentType: "privacy", Version: versions.Privacy, ConsentedAt: now},
	}
	// 同じ版への再送は元の日時を保持する。新しい版だけ履歴に追加する。
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&events).Error
}
