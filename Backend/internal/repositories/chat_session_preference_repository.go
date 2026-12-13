package repositories

import (
	"Backend/internal/models"
	"context"
	"errors"

	"time"

	"gorm.io/gorm"
)

// ChatSessionPreferenceRepository は、チャット診断で本人が伝えた希望（分野・勤務地。SOCAIAGENT-850）を読み書きする。
type ChatSessionPreferenceRepository struct {
	db *gorm.DB
}

func NewChatSessionPreferenceRepository(db *gorm.DB) *ChatSessionPreferenceRepository {
	return &ChatSessionPreferenceRepository{db: db}
}

// Find は、本人のセッションの希望。まだ無ければ nil, nil。user_id でも絞る（他人のセッションIDを渡されても読まない）。
func (r *ChatSessionPreferenceRepository) Find(ctx context.Context, userID uint, sessionID string) (*models.ChatSessionPreference, error) {
	var p models.ChatSessionPreference
	err := r.db.WithContext(ctx).Where("session_id = ? AND user_id = ?", sessionID, userID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Save は、本人のセッションの希望を更新し、無ければ作る。
// 更新は user_id でも絞る。他人の行があるセッションIDでは作成が主キーの重複で失敗する（上書きしない）。
func (r *ChatSessionPreferenceRepository) Save(ctx context.Context, p *models.ChatSessionPreference) error {
	res := r.db.WithContext(ctx).Model(&models.ChatSessionPreference{}).
		Where("session_id = ? AND user_id = ?", p.SessionID, p.UserID).
		Updates(map[string]any{"industries": p.Industries, "prefectures": p.Prefectures, "asking": p.Asking, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	// 同じミリ秒に2回保存すると更新行数が 0 になる。本人の行が既にあれば作らない
	if existing, err := r.Find(ctx, p.UserID, p.SessionID); err != nil || existing != nil {
		return err
	}
	return r.db.WithContext(ctx).Create(p).Error
}
