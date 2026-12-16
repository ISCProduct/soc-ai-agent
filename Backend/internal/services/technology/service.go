// Package technology は技術のマスターと、学生の技術の3段階の自己評価を扱う（SOCAIAGENT-920）。
// マッチングスコア（user_weight_scores）には反映しない。
package technology

import (
	"context"
	"fmt"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

const (
	MinLevel = 1
	MaxLevel = 3
	// MaxUserTechnologies は学生1人が登録できる技術の数の上限。
	MaxUserTechnologies = 50
	DefaultSearchLimit  = 20
	MaxSearchLimit      = 50
)

// ValidationError は入力の誤り。コントローラが 422 にする。
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// Item は学生が登録する技術1件。
type Item struct {
	TechnologyID uint `json:"technology_id"`
	Level        int  `json:"level"`
}

type Service struct {
	repo *repositories.TechnologyRepository
}

func NewService(repo *repositories.TechnologyRepository) *Service {
	return &Service{repo: repo}
}

// ClampLimit は検索の件数を既定値と上限の範囲に収める。
func ClampLimit(limit int) int {
	if limit <= 0 {
		return DefaultSearchLimit
	}
	return min(limit, MaxSearchLimit)
}

// Search は技術のマスターを検索する。
func (s *Service) Search(ctx context.Context, q string, limit int) ([]models.Technology, error) {
	return s.repo.Search(ctx, q, ClampLimit(limit))
}

// ListForUser は学生の技術を返す。
func (s *Service) ListForUser(ctx context.Context, userID uint) ([]repositories.UserTechnologyRow, error) {
	return s.repo.ListForUser(ctx, userID)
}

// ReplaceForUser は学生の技術を items でまるごと置き換え、保存後の一覧を返す。空なら全部消す。
func (s *Service) ReplaceForUser(ctx context.Context, userID uint, items []Item) ([]repositories.UserTechnologyRow, error) {
	if err := validateItems(items); err != nil {
		return nil, err
	}
	rows := make([]models.UserTechnology, len(items))
	ids := make([]uint, len(items))
	for i, it := range items {
		rows[i] = models.UserTechnology{UserID: userID, TechnologyID: it.TechnologyID, Level: it.Level}
		ids[i] = it.TechnologyID
	}
	if len(ids) > 0 {
		n, err := s.repo.CountByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		if n != int64(len(ids)) {
			return nil, ValidationError("登録できない技術が含まれています")
		}
	}
	if err := s.repo.ReplaceForUser(ctx, userID, rows); err != nil {
		return nil, err
	}
	return s.repo.ListForUser(ctx, userID)
}

func validateItems(items []Item) error {
	if len(items) > MaxUserTechnologies {
		return ValidationError(fmt.Sprintf("技術は%d件まで登録できます", MaxUserTechnologies))
	}
	seen := make(map[uint]bool, len(items))
	for _, it := range items {
		if it.TechnologyID == 0 {
			return ValidationError("技術を指定してください")
		}
		if it.Level < MinLevel || it.Level > MaxLevel {
			return ValidationError(fmt.Sprintf("レベルは%d〜%dで指定してください", MinLevel, MaxLevel))
		}
		if seen[it.TechnologyID] {
			return ValidationError("同じ技術が重複しています")
		}
		seen[it.TechnologyID] = true
	}
	return nil
}
