package repositories

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"Backend/internal/models"
)

// SaveUnverifiedCapitalRelation は出典つき・未確認の資本関係を1件保存する（SOCAIAGENT-1002。企業の IR・プレスリリース由来）。
//
// 同じ2社の資本関係（向き・種別を問わない）に、確認済み（verification_status=verified）か
// EDINET 由来（source_type=edinet）の行があれば、書かずに false を返す。未確認の値で確かな値を上書きしないため。
// 同じ向きの行（AI 推定の legacy・前回の未確認）があればその行を更新し（比率で子会社/関連会社が変わる）、無ければ作る。
// 説明（description）は既存の行の値を残す。
func (r *CompanyRelationRepository) SaveUnverifiedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) (bool, error) {
	if rel == nil || rel.ParentID == nil || rel.ChildID == nil || !models.IsCapitalRelationType(rel.RelationType) {
		return false, fmt.Errorf("資本関係の親・子・種別が必要です")
	}
	parentID, childID := *rel.ParentID, *rel.ChildID
	saved := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []models.CompanyRelation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("relation_type IN ? AND ((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?))",
				[]string{"capital_subsidiary", "capital_affiliate"}, parentID, childID, childID, parentID).
			Find(&rows).Error; err != nil {
			return err
		}
		var same *models.CompanyRelation
		for i := range rows {
			if rows[i].VerificationStatus == "verified" || rows[i].SourceType == "edinet" {
				return nil
			}
			if same == nil && rows[i].ParentID != nil && *rows[i].ParentID == parentID {
				same = &rows[i]
			}
		}
		saved = true
		if same == nil {
			rel.VerificationStatus = "unverified"
			rel.IsActive = true
			return tx.Create(rel).Error
		}
		same.RelationType = rel.RelationType
		same.Ratio = rel.Ratio
		same.SourceType = rel.SourceType
		same.SourceURL = rel.SourceURL
		same.SourceTitle = rel.SourceTitle
		same.SourceLocator = rel.SourceLocator
		same.SourceExcerpt = rel.SourceExcerpt
		same.SourceAsOf = rel.SourceAsOf
		same.SourceFetchedAt = rel.SourceFetchedAt
		same.VerificationStatus = "unverified"
		same.IsActive = true
		return tx.Save(same).Error
	})
	if err != nil {
		return false, err
	}
	return saved, nil
}
