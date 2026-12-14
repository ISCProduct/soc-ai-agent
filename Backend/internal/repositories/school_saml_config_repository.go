package repositories

import (
	"context"
	"errors"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SchoolSAMLConfigRepository は学校ごとの SAML ログインの設定を扱う（SOCAIAGENT-858）。
type SchoolSAMLConfigRepository struct {
	db *gorm.DB
}

func NewSchoolSAMLConfigRepository(db *gorm.DB) *SchoolSAMLConfigRepository {
	return &SchoolSAMLConfigRepository{db: db}
}

func (r *SchoolSAMLConfigRepository) FindBySchoolID(ctx context.Context, schoolID uint) (*models.SchoolSAMLConfig, error) {
	var cfg models.SchoolSAMLConfig
	if err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).First(&cfg).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &cfg, nil
}

// Save は school_id の一意制約で上書きする。同じ学校に2行できない。
func (r *SchoolSAMLConfigRepository) Save(ctx context.Context, cfg *models.SchoolSAMLConfig) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "school_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "idp_metadata_xml", "idp_display_name", "attr_email", "attr_name", "attr_affiliation", "student_values", "allowed_email_domains", "updated_at"}),
	}).Create(cfg).Error
}

func (r *SchoolSAMLConfigRepository) ListEnabled(ctx context.Context) ([]models.SchoolSAMLConfig, error) {
	var cfgs []models.SchoolSAMLConfig
	err := r.db.WithContext(ctx).Where("status = ?", models.SAMLStatusEnabled).Order("school_id").Find(&cfgs).Error
	return cfgs, err
}

func (r *SchoolSAMLConfigRepository) ListWithDomains(ctx context.Context) ([]models.SchoolSAMLConfig, error) {
	var cfgs []models.SchoolSAMLConfig
	err := r.db.WithContext(ctx).Where("allowed_email_domains <> ''").Order("school_id").Find(&cfgs).Error
	return cfgs, err
}
