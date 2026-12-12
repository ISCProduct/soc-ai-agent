package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// ChatPreferenceRepository はチャット診断セッションとプロフィールの希望を読む（SOCAIAGENT-850）。
type ChatPreferenceRepository struct {
	db *gorm.DB
}

func NewChatPreferenceRepository(db *gorm.DB) *ChatPreferenceRepository {
	return &ChatPreferenceRepository{db: db}
}

// SessionPreferences はセッションの分野・勤務地を返し、空なら user_preferences で補う。
func (r *ChatPreferenceRepository) SessionPreferences(ctx context.Context, userID uint, sessionID string) (models.ChatPreference, error) {
	out := models.ChatPreference{}
	db := r.db.WithContext(ctx)
	ctxRepo := NewConversationContextRepository(db)
	if sessionID != "" {
		if loc, err := ctxRepo.GetDesiredLocation(ctx, sessionID); err != nil {
			return out, err
		} else {
			out.DesiredLocation = loc
		}
		if name, err := r.sessionIndustryName(ctx, sessionID); err != nil {
			return out, err
		} else {
			out.DesiredIndustryName = name
		}
	}

	pref, err := NewUserPreferenceRepository(db).FindByUserID(userID)
	if err != nil {
		return out, err
	}
	if pref == nil {
		return out, nil
	}
	if out.DesiredLocation == "" {
		out.DesiredLocation = strings.TrimSpace(pref.DesiredLocation)
	}
	if out.DesiredIndustryName == "" && pref.DesiredIndustryID != nil && *pref.DesiredIndustryID > 0 {
		var name string
		if err := db.Table("industries").Select("name").Where("id = ?", *pref.DesiredIndustryID).Scan(&name).Error; err != nil {
			return out, err
		}
		out.DesiredIndustryName = strings.TrimSpace(name)
	}
	return out, nil
}

func (r *ChatPreferenceRepository) sessionIndustryName(ctx context.Context, sessionID string) (string, error) {
	db := r.db.WithContext(ctx)
	ctxRow, err := NewConversationContextRepository(db).GetBySessionID(sessionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	raw := strings.TrimSpace(ctxRow.IndustryIDs)
	if raw == "" || raw == "[]" {
		return "", nil
	}
	var ids []uint
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return "", err
	}
	if len(ids) == 0 || ids[0] == 0 {
		return "", nil
	}
	var name string
	if err := db.Table("industries").Select("name").Where("id = ?", ids[0]).Scan(&name).Error; err != nil {
		return "", err
	}
	return strings.TrimSpace(name), nil
}
