package repositories

import (
	"Backend/internal/models"
	"Backend/internal/prefecture"
	"context"
	"encoding/json"
	"errors"
	"sort"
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

// CapturePreferenceHints は自由記述と industry_id から勤務地・分野を初回だけ保存する（SOCAIAGENT-850）。
// 職種が既に決まっているターンでも勤務地だけ後から書かれた場合に拾えるよう、呼び出し側は毎メッセージ呼ぶ。
func (r *ConversationContextRepository) CapturePreferenceHints(ctx context.Context, userID uint, sessionID, message string, industryID uint) error {
	if loc := prefecture.ExtractHint(message); loc != "" {
		if err := r.SetDesiredLocation(ctx, userID, sessionID, loc); err != nil {
			return err
		}
	}
	ids := []uint{}
	if industryID > 0 {
		ids = []uint{industryID}
	} else {
		ids = r.matchIndustryIDsFromText(ctx, message)
	}
	return r.SetIndustryIDs(ctx, userID, sessionID, ids)
}

// matchIndustryIDsFromText は本文から業界マスタを緩く当てる。長いヒントを優先。
func (r *ConversationContextRepository) matchIndustryIDsFromText(ctx context.Context, text string) []uint {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	type row struct {
		ID   uint
		Name string
	}
	var rows []row
	if err := r.db.WithContext(ctx).Table("industries").
		Select("id, name").Where("is_active = ?", true).Scan(&rows).Error; err != nil {
		return nil
	}
	// マスタ名そのものが本文にあれば最優先（長い名前から）。
	sort.Slice(rows, func(i, j int) bool { return len(rows[i].Name) > len(rows[j].Name) })
	for _, row := range rows {
		if row.Name != "" && strings.Contains(text, row.Name) {
			return []uint{row.ID}
		}
	}
	type hint struct {
		word string
		id   uint
	}
	var hints []hint
	for _, row := range rows {
		for _, word := range industryHintWords(row.Name) {
			if word != "" && strings.Contains(text, word) {
				hints = append(hints, hint{word: word, id: row.ID})
			}
		}
	}
	if len(hints) == 0 {
		return nil
	}
	sort.Slice(hints, func(i, j int) bool { return len(hints[i].word) > len(hints[j].word) })
	return []uint{hints[0].id}
}

func industryHintWords(name string) []string {
	name = strings.TrimSpace(name)
	out := []string{name}
	switch {
	case strings.Contains(name, "情報通信"):
		out = append(out, "IT", "ソフトウェア", "Web", "ウェブ")
	case strings.Contains(name, "医療"):
		out = append(out, "医療", "福祉", "ヘルスケア")
	case strings.Contains(name, "金融"):
		out = append(out, "金融", "保険", "銀行")
	case strings.Contains(name, "製造"):
		out = append(out, "製造", "メーカー")
	case strings.Contains(name, "コンサル"):
		out = append(out, "コンサル")
	case strings.Contains(name, "教育"):
		out = append(out, "教育")
	}
	return out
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
