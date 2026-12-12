package repositories

import (
	"context"

	"gorm.io/gorm"

	"Backend/internal/models"
)

// ContactInquiryRepository はお問い合わせの永続化（SOCAIAGENT-895）。
type ContactInquiryRepository struct {
	db *gorm.DB
}

func NewContactInquiryRepository(db *gorm.DB) *ContactInquiryRepository {
	return &ContactInquiryRepository{db: db}
}

// Create は問い合わせを 1 行保存し、採番した ID を q に戻す。
func (r *ContactInquiryRepository) Create(ctx context.Context, q *models.ContactInquiry) error {
	return r.db.WithContext(ctx).Create(q).Error
}
