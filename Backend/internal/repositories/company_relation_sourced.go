package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"Backend/internal/models"
)

const (
	relationSourceEDINET      = "edinet"
	relationVerified          = "verified"
	relationUnverified        = "unverified"
	relationLegacy            = "legacy"
	relationCapitalSubsidiary = "capital_subsidiary"
	relationCapitalAffiliate  = "capital_affiliate"
)

// SaveUnverifiedCapitalRelation は出典つき・未確認の資本関係を1件保存する（SOCAIAGENT-1002。企業の IR・プレスリリース由来）。
// 保存したら true、保護された行があって書かなかったら false を返す。
//
//   - 同じ2社の資本関係（向き・種別を問わない）に、確認済み（verified）か EDINET 由来の行があれば書かない。
//     未確認の値で確かな値を上書きしないため。
//   - 同じ向きの行は、同じ種別の行を優先して1行を選んで更新する（比率で子会社/関連会社が変わる）。
//     その行が無効（is_active=false）なら書かない（管理者の無効化を復活させない）。説明（description）は残す。
//   - 逆向きの legacy / 未確認の行は、矛盾するので同じトランザクションで無効にする。
//   - 行ロックのデッドロック（1213）・ロック待ちの期限切れ（1205）は1回だけやり直す。
func (r *CompanyRelationRepository) SaveUnverifiedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) (bool, error) {
	if rel == nil || rel.ParentID == nil || rel.ChildID == nil || !models.IsCapitalRelationType(rel.RelationType) {
		return false, fmt.Errorf("資本関係の親・子・種別が必要です")
	}
	saved, err := r.saveUnverifiedCapitalRelation(ctx, rel)
	if isLockRetryable(err) {
		saved, err = r.saveUnverifiedCapitalRelation(ctx, rel)
	}
	return saved, err
}

func isLockRetryable(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && (mysqlErr.Number == 1213 || mysqlErr.Number == 1205)
}

func (r *CompanyRelationRepository) saveUnverifiedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) (bool, error) {
	parentID, childID := *rel.ParentID, *rel.ChildID
	saved := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []models.CompanyRelation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("relation_type IN ? AND ((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?))",
				[]string{relationCapitalSubsidiary, relationCapitalAffiliate}, parentID, childID, childID, parentID).
			Order("id").
			Find(&rows).Error; err != nil {
			return err
		}
		var same *models.CompanyRelation
		var reverse []uint
		for i := range rows {
			row := &rows[i]
			if row.VerificationStatus == relationVerified || row.SourceType == relationSourceEDINET {
				return nil
			}
			if row.ParentID != nil && *row.ParentID == parentID {
				if same == nil || (same.RelationType != rel.RelationType && row.RelationType == rel.RelationType) {
					same = row
				}
				continue
			}
			if row.IsActive && (row.VerificationStatus == "" || row.VerificationStatus == relationLegacy || row.VerificationStatus == relationUnverified) {
				reverse = append(reverse, row.ID)
			}
		}
		if same != nil && !same.IsActive {
			return nil
		}
		if same == nil {
			rel.VerificationStatus = relationUnverified
			rel.IsActive = true
			if err := tx.Create(rel).Error; err != nil {
				return err
			}
		} else {
			same.RelationType = rel.RelationType
			same.Ratio = rel.Ratio
			same.SourceType = rel.SourceType
			same.SourceURL = rel.SourceURL
			same.SourceTitle = rel.SourceTitle
			same.SourceLocator = rel.SourceLocator
			same.SourceExcerpt = rel.SourceExcerpt
			same.SourceAsOf = rel.SourceAsOf
			same.SourceFetchedAt = rel.SourceFetchedAt
			same.VerificationStatus = relationUnverified
			if err := tx.Save(same).Error; err != nil {
				return err
			}
		}
		if len(reverse) > 0 {
			if err := tx.Model(&models.CompanyRelation{}).Where("id IN ?", reverse).Update("is_active", false).Error; err != nil {
				return err
			}
		}
		saved = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return saved, nil
}
