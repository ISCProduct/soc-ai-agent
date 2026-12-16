package repositories

import (
	"context"

	"Backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TechnologyRepository は技術のマスターと学生の技術登録を扱う（SOCAIAGENT-920）。
type TechnologyRepository struct {
	db *gorm.DB
}

func NewTechnologyRepository(db *gorm.DB) *TechnologyRepository {
	return &TechnologyRepository{db: db}
}

// UserTechnologyRow は学生の技術1件。技術名と分類をマスターから引いて添える。
type UserTechnologyRow struct {
	TechnologyID uint   `json:"technology_id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Level        int    `json:"level"`
}

// Search は技術名・別名の部分一致で最大 limit 件を返す。q が空なら名前順に先頭から返す。
// 名前の完全一致 → 前方一致 → それ以外の順に並べる（「Go」で Django より Go を先に出す）。
func (r *TechnologyRepository) Search(ctx context.Context, q string, limit int) ([]models.Technology, error) {
	// gorm は並び順の式と列を併用すると片方を落とすため、name も同じ式に含める。
	query := r.db.WithContext(ctx).Model(&models.Technology{}).Order("name")
	if q != "" {
		escaped := escapeCompanyNameLike(q)
		like := "%" + escaped + "%"
		query = r.db.WithContext(ctx).Model(&models.Technology{}).
			Where("name LIKE ? ESCAPE '!' OR aliases LIKE ? ESCAPE '!'", like, like).
			Order(clause.OrderBy{Expression: clause.Expr{
				SQL:                "CASE WHEN name = ? THEN 0 WHEN name LIKE ? ESCAPE '!' THEN 1 ELSE 2 END, name",
				Vars:               []any{q, escaped + "%"},
				WithoutParentheses: true,
			}})
	}
	var out []models.Technology
	err := query.Limit(limit).Find(&out).Error
	return out, err
}

// CountByIDs は ids のうちマスターに存在する件数を返す。
func (r *TechnologyRepository) CountByIDs(ctx context.Context, ids []uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.Technology{}).Where("id IN ?", ids).Count(&n).Error
	return n, err
}

// ListForUser は学生の技術を技術名の順に返す。
func (r *TechnologyRepository) ListForUser(ctx context.Context, userID uint) ([]UserTechnologyRow, error) {
	out := []UserTechnologyRow{}
	err := r.db.WithContext(ctx).Table("user_technologies AS ut").
		Select("ut.technology_id, t.name, t.category, ut.level").
		Joins("JOIN technologies AS t ON t.id = ut.technology_id").
		Where("ut.user_id = ?", userID).
		Order("t.name").
		Scan(&out).Error
	return out, err
}

// ReplaceForUser は学生の技術をまるごと入れ替える。消して入れ直すまでを1つのトランザクションで行う。
func (r *TechnologyRepository) ReplaceForUser(ctx context.Context, userID uint, rows []models.UserTechnology) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&models.UserTechnology{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	})
}
