package repositories

import (
	"context"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// integrationClientListLimit は管理画面の一覧で返す上限。1校あたりの認証情報は数件の想定。
const integrationClientListLimit = 500

// IntegrationClientRepository は学校向け外部 API の認証情報を扱う（SOCAIAGENT-857）。
type IntegrationClientRepository struct {
	db *gorm.DB
}

func NewIntegrationClientRepository(db *gorm.DB) *IntegrationClientRepository {
	return &IntegrationClientRepository{db: db}
}

func (r *IntegrationClientRepository) Create(ctx context.Context, c *models.IntegrationClient) error {
	return r.db.WithContext(ctx).Create(c).Error
}

// FindByID は無ければ repository.ErrNotFound（= gorm.ErrRecordNotFound）を返す。
func (r *IntegrationClientRepository) FindByID(ctx context.Context, id uint) (*models.IntegrationClient, error) {
	var c models.IntegrationClient
	if err := r.db.WithContext(ctx).First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// FindByClientID は公開 ID で引く。無ければ repository.ErrNotFound を返す。
func (r *IntegrationClientRepository) FindByClientID(ctx context.Context, clientID string) (*models.IntegrationClient, error) {
	var c models.IntegrationClient
	if err := r.db.WithContext(ctx).Where("client_id = ?", clientID).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// ListBySchoolIDs は指定した学校の認証情報を新しい順で返す。学校が空なら問い合わせずに空を返す。
func (r *IntegrationClientRepository) ListBySchoolIDs(ctx context.Context, schoolIDs []uint) ([]models.IntegrationClient, error) {
	list := []models.IntegrationClient{}
	if len(schoolIDs) == 0 {
		return list, nil
	}
	err := r.db.WithContext(ctx).Where("school_id IN ?", schoolIDs).
		Order("id DESC").Limit(integrationClientListLimit).Find(&list).Error
	return list, err
}

// ListAll は全校の認証情報を新しい順で返す（担当校の制限が無いシステム管理者向け）。
func (r *IntegrationClientRepository) ListAll(ctx context.Context) ([]models.IntegrationClient, error) {
	list := []models.IntegrationClient{}
	err := r.db.WithContext(ctx).Order("id DESC").Limit(integrationClientListLimit).Find(&list).Error
	return list, err
}

// Revoke は有効な認証情報を停止する。停止した行があれば true。
func (r *IntegrationClientRepository) Revoke(ctx context.Context, id uint, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.IntegrationClient{}).
		Where("id = ? AND status = ?", id, models.IntegrationClientStatusActive).
		Updates(map[string]any{"status": models.IntegrationClientStatusRevoked, "revoked_at": at})
	return res.RowsAffected > 0, res.Error
}

// TouchLastUsed は最終利用日時を記録する。
func (r *IntegrationClientRepository) TouchLastUsed(ctx context.Context, id uint, at time.Time) error {
	return r.db.WithContext(ctx).Model(&models.IntegrationClient{}).
		Where("id = ?", id).UpdateColumn("last_used_at", at).Error
}

// LookupCompanies は会社を法人番号（優先）か社名の完全一致で引く。
// ゲスト投稿で入った審査前の企業は返さない（#1409 と同じ扱い）。
func (r *IntegrationClientRepository) LookupCompanies(ctx context.Context, corporateNumber, name string, limit int) ([]models.Company, error) {
	q := r.db.WithContext(ctx).Model(&models.Company{}).
		Select("id", "name", "corporate_number").
		Where("is_guest_entry = ?", false)
	if corporateNumber != "" {
		q = q.Where("corporate_number = ?", corporateNumber)
	} else {
		q = q.Where("name = ?", name)
	}
	list := []models.Company{}
	err := q.Order("id ASC").Limit(limit).Find(&list).Error
	return list, err
}
