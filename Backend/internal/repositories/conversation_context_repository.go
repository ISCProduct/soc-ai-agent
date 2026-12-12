package repositories

import (
	"Backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
)

type ConversationContextRepository struct {
	db *gorm.DB
}

func NewConversationContextRepository(db *gorm.DB) *ConversationContextRepository {
	return &ConversationContextRepository{db: db}
}

func (r *ConversationContextRepository) GetBySessionID(sessionID string) (*models.ConversationContext, error) {
	var ctx models.ConversationContext
	if err := r.db.Where("session_id = ?", sessionID).First(&ctx).Error; err != nil {
		return nil, err
	}
	return &ctx, nil
}

func (r *ConversationContextRepository) GetOrCreate(userID uint, sessionID string) (*models.ConversationContext, error) {
	ctx, err := r.GetBySessionID(sessionID)
	if err == nil {
		return ctx, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	newCtx := &models.ConversationContext{
		UserID:         userID,
		SessionID:      sessionID,
		IndustryIDs:    "[]",
		JobCategoryIDs: "[]",
		AnswerHistory:  "[]",
	}
	if err := r.db.Create(newCtx).Error; err != nil {
		return nil, err
	}
	return newCtx, nil
}

func (r *ConversationContextRepository) SetJobCategoryID(userID uint, sessionID string, jobCategoryID uint) error {
	ctx, err := r.GetOrCreate(userID, sessionID)
	if err != nil {
		return err
	}
	ids, err := json.Marshal([]uint{jobCategoryID})
	if err != nil {
		return err
	}
	return r.db.Model(ctx).Update("job_category_ids", string(ids)).Error
}

func (r *ConversationContextRepository) GetJobCategoryID(sessionID string) (uint, error) {
	ctx, err := r.GetBySessionID(sessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	if strings.TrimSpace(ctx.JobCategoryIDs) == "" {
		return 0, nil
	}
	var ids []uint
	if err := json.Unmarshal([]byte(ctx.JobCategoryIDs), &ids); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return ids[0], nil
}

// SetDesiredLocation はチャットで伝えた希望勤務地を保存する。空や空白のみは無視（上書きしない）。
func (r *ConversationContextRepository) SetDesiredLocation(ctx context.Context, userID uint, sessionID string, location string) error {
	location = strings.TrimSpace(location)
	if location == "" {
		return nil
	}
	row, err := r.GetOrCreate(userID, sessionID)
	if err != nil {
		return err
	}
	// 最初に拾った希望を正とする（後から空や別値で消さない）。
	return r.db.WithContext(ctx).Model(&models.ConversationContext{}).
		Where("id = ? AND desired_location = ''", row.ID).
		Update("desired_location", location).Error
}

// GetDesiredLocation はセッションの希望勤務地。無ければ空。
func (r *ConversationContextRepository) GetDesiredLocation(ctx context.Context, sessionID string) (string, error) {
	row, err := r.GetBySessionID(sessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	_ = ctx
	return strings.TrimSpace(row.DesiredLocation), nil
}

// SetIndustryIDs はチャットで伝えた希望分野（業界ID）を保存する。空は無視。
func (r *ConversationContextRepository) SetIndustryIDs(ctx context.Context, userID uint, sessionID string, industryIDs []uint) error {
	if len(industryIDs) == 0 {
		return nil
	}
	row, err := r.GetOrCreate(userID, sessionID)
	if err != nil {
		return err
	}
	// 既に入っていれば上書きしない。
	if raw := strings.TrimSpace(row.IndustryIDs); raw != "" && raw != "[]" {
		return nil
	}
	ids, err := json.Marshal(industryIDs)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(row).Update("industry_ids", string(ids)).Error
}

// SetSessionSummary はセッションに対する短い LLM 要約を保存します。既存レコードがなければ作成します。
func (r *ConversationContextRepository) SetSessionSummary(userID uint, sessionID string, summary string) error {
	ctx, err := r.GetOrCreate(userID, sessionID)
	if err != nil {
		return err
	}
	return r.db.Model(ctx).Updates(map[string]any{"llm_summary": summary}).Error
}

// SetConsultIntent は相談の意図を保存する。既に保存済みなら上書きしない（最初の選択を正とする）。
func (r *ConversationContextRepository) SetConsultIntent(userID uint, sessionID string, intent string) error {
	ctx, err := r.GetOrCreate(userID, sessionID)
	if err != nil {
		return err
	}
	return r.db.Model(&models.ConversationContext{}).
		Where("id = ? AND consult_intent = ''", ctx.ID).
		Update("consult_intent", intent).Error
}

// GetConsultIntent は保存した相談の意図を返す。セッションが無い・未選択のときは空文字。
func (r *ConversationContextRepository) GetConsultIntent(sessionID string) (string, error) {
	ctx, err := r.GetBySessionID(sessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return ctx.ConsultIntent, nil
}
