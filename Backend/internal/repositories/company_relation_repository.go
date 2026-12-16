package repositories

import (
	"Backend/internal/models"
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

type CompanyRelationRepository struct {
	db *gorm.DB
}

func NewCompanyRelationRepository(db *gorm.DB) *CompanyRelationRepository {
	return &CompanyRelationRepository{db: db}
}

func (r *CompanyRelationRepository) UpsertBusinessRelation(fromID, toID uint, relationType, description string) error {
	var existing models.CompanyRelation
	err := r.db.Where("from_id = ? AND to_id = ? AND relation_type = ?", fromID, toID, relationType).
		First(&existing).Error
	if err == nil {
		existing.Description = description
		existing.IsActive = true
		return r.db.Save(&existing).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	relation := models.CompanyRelation{
		FromID:       &fromID,
		ToID:         &toID,
		RelationType: relationType,
		Description:  description,
		IsActive:     true,
	}
	return r.db.Create(&relation).Error
}

func derefID(id *uint) uint {
	if id == nil {
		return 0
	}
	return *id
}

// canOverwriteRelation は、既存の関係を新しい値で上書きしてよいかを返す（SOCAIAGENT-1001）。
// 出典の確かさ（models.CompanyRelation.SourceRank）が下の値では上書きしない。
// 同じ確かさなら、出典の時点（source_as_of）が古い値で新しい値を上書きしない。
func canOverwriteRelation(old, next models.CompanyRelation) bool {
	if o, n := old.SourceRank(), next.SourceRank(); o != n {
		return n > o
	}
	return old.SourceAsOf == nil || next.SourceAsOf == nil || !next.SourceAsOf.Before(*old.SourceAsOf)
}

// UpsertCapitalRelation は資本関係を parent_id / child_id で保存する。
// 資本図（CompanyDiagram）はこのカラムを参照するため、business の from/to には書かない。
//
// 出典を持たない値（AI 推定）の保存に使う。同じ2社の間に出典のある資本関係（SourceRank > 0）があれば、
// 種別・向きが違っても何も書かない（EDINET・確認済み CSV・取り込み・シードの値を AI 推定で上書き・矛盾させない。SOCAIAGENT-1000/1001）。
// ratio が nil（比率不明）なら既存の比率を消さない。実際に書いたかを返す（守られて書かなかった組を件数に数えないため）。
func (r *CompanyRelationRepository) UpsertCapitalRelation(parentID, childID uint, relationType string, ratio *float64, description string) (bool, error) {
	if !models.IsCapitalRelationType(relationType) {
		relationType = "capital_affiliate"
	}

	var pair []models.CompanyRelation
	if err := r.db.Where("((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?)) AND relation_type LIKE ?",
		parentID, childID, childID, parentID, "capital%").Find(&pair).Error; err != nil {
		return false, err
	}
	for _, p := range pair {
		if p.SourceRank() > 0 {
			return false, nil
		}
	}
	// 説明が書き換わったシードの行は列では見分けられないので、親子の法人番号でも確かめる（SOCAIAGENT-1000 と同じ条件）。
	corp := map[uint]string{}
	if len(pair) > 0 {
		var companies []models.Company
		if err := r.db.Unscoped().Select("id", "corporate_number").Where("id IN ?", []uint{parentID, childID}).Find(&companies).Error; err != nil {
			return false, err
		}
		for _, c := range companies {
			corp[c.ID] = c.CorporateNumber
		}
	}
	var existing *models.CompanyRelation
	for i := range pair {
		p := &pair[i]
		if models.IsSeedCapitalPair(corp[derefID(p.ParentID)], corp[derefID(p.ChildID)]) {
			return false, nil
		}
		if existing == nil && p.ParentID != nil && *p.ParentID == parentID && p.ChildID != nil && *p.ChildID == childID && p.RelationType == relationType {
			existing = p
		}
	}
	if existing != nil {
		existing.Description = description
		if ratio != nil {
			existing.Ratio = ratio
		}
		existing.IsActive = true
		return true, r.db.Save(existing).Error
	}

	relation := models.CompanyRelation{
		ParentID:     &parentID,
		ChildID:      &childID,
		RelationType: relationType,
		Ratio:        ratio,
		Description:  description,
		IsActive:     true,
	}
	return true, r.db.Create(&relation).Error
}

// supersedes は、next を書いたときに同じ2社の他の資本関係 old を無効にしてよいかを返す（SOCAIAGENT-1001）。
// 確かさが下の行、または同じ確かさで基準日が古い（無い）行が対象。基準日が同じか新しい行は残す。
func supersedes(next, old models.CompanyRelation) bool {
	if o, n := old.SourceRank(), next.SourceRank(); o != n {
		return n > o
	}
	return next.SourceAsOf != nil && (old.SourceAsOf == nil || old.SourceAsOf.Before(*next.SourceAsOf))
}

// UpsertSourcedCapitalRelation は出典つきの資本関係（EDINET の有価証券報告書など）を parent_id / child_id / relation_type で保存する。
//   - 既存の行は canOverwriteRelation が許すときだけ、比率・説明・出典をまとめて置き換える。同じ値で何度呼んでも行は増えない。
//   - 同じ組の行が論理削除されていれば、人が外したものとして何も書かない（作り直さない）。
//     無効（is_active=false）は下の supersedes が付ける印なので、canOverwriteRelation が許せば有効に戻して書く。
//   - 同じ2社（両方向・全種別）に、この値より確かな、または同じ確かさで新しい期の有効な行があれば何も書かない。
//   - 書いたときは、同じ2社（両方向）の他の資本関係のうち supersedes が許す行を同じトランザクションで無効にする
//     （AI 推定の別種別・逆向き、前期の別種別が残って矛盾しないように）。
//
// ponytail: 読んでから書くので、同じ組を同時に書くと後勝ちになる。取り込みは日次ジョブ1本なので行ロックは入れない。
func (r *CompanyRelationRepository) UpsertSourcedCapitalRelation(ctx context.Context, rel *models.CompanyRelation) error {
	if rel == nil || rel.ParentID == nil || rel.ChildID == nil || !models.IsCapitalRelationType(rel.RelationType) {
		return fmt.Errorf("出典つきの資本関係には parent_id・child_id・capital_ の種別が必要です")
	}
	parentID, childID := *rel.ParentID, *rel.ChildID
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pair []models.CompanyRelation
		if err := tx.Unscoped().Where("((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?)) AND relation_type LIKE ?",
			parentID, childID, childID, parentID, "capital%").Find(&pair).Error; err != nil {
			return err
		}
		// 同じ組の行は、論理削除されていない行を優先する（無ければ論理削除された行）。
		var existing *models.CompanyRelation
		for i := range pair {
			if derefID(pair[i].ParentID) != parentID || derefID(pair[i].ChildID) != childID || pair[i].RelationType != rel.RelationType {
				continue
			}
			if existing == nil || (existing.DeletedAt.Valid && !pair[i].DeletedAt.Valid) {
				existing = &pair[i]
			}
		}
		// 同じ2社（両方向・全種別）に、この値より確かな、または同じ確かさで新しい期の有効な行があれば書かない。
		// 相手側の会社の古い有報が後から来たときに、古い期の値を有効に戻して矛盾させないため（新規作成も含む）。
		for _, p := range pair {
			if !p.DeletedAt.Valid && p.IsActive && supersedes(p, *rel) {
				return nil
			}
		}
		written := rel
		switch {
		case existing == nil:
			if err := tx.Create(rel).Error; err != nil {
				return err
			}
		case existing.DeletedAt.Valid || !canOverwriteRelation(*existing, *rel):
			return nil
		default:
			existing.Ratio = rel.Ratio
			existing.Description = rel.Description
			existing.SourceType = rel.SourceType
			existing.SourceURL = rel.SourceURL
			existing.SourceTitle = rel.SourceTitle
			existing.SourceLocator = rel.SourceLocator
			existing.SourceExcerpt = rel.SourceExcerpt
			existing.SourceAsOf = rel.SourceAsOf
			existing.SourceFetchedAt = rel.SourceFetchedAt
			existing.VerificationStatus = rel.VerificationStatus
			existing.IsActive = true
			if err := tx.Save(existing).Error; err != nil {
				return err
			}
			written = existing
		}
		var stale []uint
		for _, p := range pair {
			if p.ID != written.ID && !p.DeletedAt.Valid && p.IsActive && supersedes(*rel, p) {
				stale = append(stale, p.ID)
			}
		}
		if len(stale) == 0 {
			return nil
		}
		return tx.Model(&models.CompanyRelation{}).Where("id IN ?", stale).Update("is_active", false).Error
	})
}

// GetRelationsByCompanyID は指定企業に関連する関係を返す。
func (r *CompanyRelationRepository) GetRelationsByCompanyID(companyID uint) ([]models.CompanyRelation, error) {
	var relations []models.CompanyRelation
	err := r.db.
		Preload("Parent").
		Preload("Child").
		Preload("From").
		Preload("To").
		Where("parent_id = ? OR child_id = ? OR from_id = ? OR to_id = ?",
			companyID, companyID, companyID, companyID).
		Where("is_active = ?", true).
		Find(&relations).Error
	return relations, err
}

// GetRelationsByCompanyIDs は複数企業に関連する関係をバッチ取得する。
func (r *CompanyRelationRepository) GetRelationsByCompanyIDs(companyIDs []uint) ([]models.CompanyRelation, error) {
	if len(companyIDs) == 0 {
		return nil, nil
	}
	var relations []models.CompanyRelation
	err := r.db.
		Where("(parent_id IN ? OR child_id IN ? OR from_id IN ? OR to_id IN ?) AND is_active = ?",
			companyIDs, companyIDs, companyIDs, companyIDs, true).
		Find(&relations).Error
	return relations, err
}

// GetMarketInfoByCompanyIDs は複数企業の市場情報をバッチ取得する。
func (r *CompanyRelationRepository) GetMarketInfoByCompanyIDs(companyIDs []uint) (map[uint]*models.CompanyMarketInfo, error) {
	if len(companyIDs) == 0 {
		return map[uint]*models.CompanyMarketInfo{}, nil
	}
	var infos []models.CompanyMarketInfo
	if err := r.db.Where("company_id IN ?", companyIDs).Find(&infos).Error; err != nil {
		return nil, err
	}
	result := make(map[uint]*models.CompanyMarketInfo, len(infos))
	for i := range infos {
		result[infos[i].CompanyID] = &infos[i]
	}
	return result, nil
}

// GetMarketInfoByCompanyID は指定企業の市場情報を返す。
func (r *CompanyRelationRepository) GetMarketInfoByCompanyID(companyID uint) (*models.CompanyMarketInfo, error) {
	var info models.CompanyMarketInfo
	err := r.db.Where("company_id = ?", companyID).First(&info).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// UpsertMarketInfo は company_market_info を upsert する。
func (r *CompanyRelationRepository) UpsertMarketInfo(info *models.CompanyMarketInfo) error {
	if info == nil {
		return fmt.Errorf("market info is nil")
	}
	var existing models.CompanyMarketInfo
	err := r.db.Where("company_id = ?", info.CompanyID).First(&existing).Error
	if err == nil {
		existing.MarketType = info.MarketType
		existing.IsListed = info.IsListed
		existing.StockCode = info.StockCode
		if info.MarketCap != nil {
			existing.MarketCap = info.MarketCap
		}
		if info.ListingDate != nil {
			existing.ListingDate = info.ListingDate
		}
		return r.db.Save(&existing).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return r.db.Create(info).Error
}
