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
	relationCapitalSubsidiary = "capital_subsidiary"
	relationCapitalAffiliate  = "capital_affiliate"
)

// SaveUnverifiedCapitalRelation は出典つき・未確認の資本関係を1件保存する（SOCAIAGENT-1002。企業の IR・プレスリリース由来）。
// 保存したら true、保護された行があって書かなかったら false を返す。
//
//   - 同じ2社の資本関係（向き・種別を問わない）に、出典のある行（確認済み・EDINET・シード・CSV 取込。
//     SourceRank > 0。説明が書き換わったシードは法人番号の組で見る）があれば書かない。未確認の値で確かな値を
//     上書きしないため。ただし自分の以前の IR・プレスリリースの未確認の行（IsUnverifiedIR）は更新する。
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
		for _, row := range rows {
			if row.HasConfirmedSource() && !row.IsUnverifiedIR() {
				return nil
			}
		}
		if len(rows) > 0 {
			// 説明が書き換わったシードの行は列では見分けられないので、親子の法人番号でも確かめる（UpsertCapitalRelation と同じ）
			var companies []models.Company
			if err := tx.Unscoped().Select("id", "corporate_number").Where("id IN ?", []uint{parentID, childID}).Find(&companies).Error; err != nil {
				return err
			}
			corp := map[uint]string{}
			for _, c := range companies {
				corp[c.ID] = c.CorporateNumber
			}
			for _, row := range rows {
				if models.IsSeedCapitalPair(corp[derefID(row.ParentID)], corp[derefID(row.ChildID)]) {
					return nil
				}
			}
		}
		var same *models.CompanyRelation
		var reverse []uint
		for i := range rows {
			row := &rows[i]
			if row.ParentID != nil && *row.ParentID == parentID {
				if same == nil || (same.RelationType != rel.RelationType && row.RelationType == rel.RelationType) {
					same = row
				}
				continue
			}
			if row.IsActive { // ここまで来た行は推定（SourceRank 0）か自分の以前の未確認の値
				reverse = append(reverse, row.ID)
			}
		}
		// 無効の行は復活させない。自分の以前の値でも、基準日の新しい値を古い値で上書きしない（EDINET と同じ判定）
		if same != nil && (!same.IsActive || !canOverwriteRelation(*same, *rel)) {
			return nil
		}
		if same == nil {
			rel.VerificationStatus = models.RelationVerificationUnverified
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
			same.VerificationStatus = models.RelationVerificationUnverified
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
