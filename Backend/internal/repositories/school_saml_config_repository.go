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
	return upsertSAMLConfig(r.db.WithContext(ctx), cfg)
}

func upsertSAMLConfig(db *gorm.DB, cfg *models.SchoolSAMLConfig) error {
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "school_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "idp_metadata_xml", "idp_display_name", "attr_email", "attr_name", "attr_affiliation", "student_values", "allowed_email_domains", "updated_at"}),
	}).Create(cfg).Error
}

// SaveWithDomainCheck は、学園の保存と同じロックを取ってから学園のドメインを読み、check で重複を確かめ、
// 通れば設定を保存する。確認から保存までを1つのトランザクションにする（SOCAIAGENT-985）。
func (r *SchoolSAMLConfigRepository) SaveWithDomainCheck(ctx context.Context, cfg *models.SchoolSAMLConfig,
	check func(orgs []models.Organization) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockLoginSettings(tx); err != nil {
			return err
		}
		orgs, err := findOrgsWithLoginSettings(tx)
		if err != nil {
			return err
		}
		if err := check(orgs); err != nil {
			return err
		}
		return upsertSAMLConfig(tx, cfg)
	})
}

func (r *SchoolSAMLConfigRepository) ListEnabled(ctx context.Context) ([]models.SchoolSAMLConfig, error) {
	var cfgs []models.SchoolSAMLConfig
	err := r.db.WithContext(ctx).Where("status = ?", models.SAMLStatusEnabled).Order("school_id").Find(&cfgs).Error
	return cfgs, err
}
