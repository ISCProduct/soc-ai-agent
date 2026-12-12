package repositories

import (
	"Backend/internal/models"
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ChatSessionPreferenceRepository は、チャット診断で本人が伝えた希望（分野・勤務地。SOCAIAGENT-850）を読み書きする。
type ChatSessionPreferenceRepository struct {
	db *gorm.DB
}

func NewChatSessionPreferenceRepository(db *gorm.DB) *ChatSessionPreferenceRepository {
	return &ChatSessionPreferenceRepository{db: db}
}

// Find は、セッションの希望。まだ無ければ nil, nil。
func (r *ChatSessionPreferenceRepository) Find(ctx context.Context, sessionID string) (*models.ChatSessionPreference, error) {
	var p models.ChatSessionPreference
	err := r.db.WithContext(ctx).Where("session_id = ?", sessionID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Save は、セッションの希望を作るか上書きする。
func (r *ChatSessionPreferenceRepository) Save(ctx context.Context, p *models.ChatSessionPreference) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "session_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"industries", "prefectures", "asking", "updated_at"}),
	}).Create(p).Error
}
