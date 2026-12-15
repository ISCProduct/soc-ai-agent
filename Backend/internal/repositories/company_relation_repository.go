package repositories

import (
	"Backend/internal/models"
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

// UpsertCapitalRelation は資本関係を parent_id / child_id で保存する。
// 資本図（CompanyDiagram）はこのカラムを参照するため、business の from/to には書かない。
//
// 出典を持たない値（AI 推定）の保存に使う。同じ2社の間に出典のある資本関係（SourceRank > 0）があれば、
// 種別・向きが違っても何も書かない（EDINET・確認済み CSV・取り込み・シードの値を AI 推定で上書き・矛盾させない。SOCAIAGENT-1000/1001）。
// ratio が nil（比率不明）なら既存の比率を消さない。
func (r *CompanyRelationRepository) UpsertCapitalRelation(parentID, childID uint, relationType string, ratio *float64, description string) error {
	if !models.IsCapitalRelationType(relationType) {
		relationType = "capital_affiliate"
	}

	var pair []models.CompanyRelation
	if err := r.db.Where("((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?)) AND relation_type LIKE ?",
		parentID, childID, childID, parentID, "capital%").Find(&pair).Error; err != nil {
		return err
	}
	for _, p := range pair {
		if p.SourceRank() > 0 {
			return nil
		}
	}
	// 説明が書き換わったシードの行は列では見分けられないので、親子の法人番号でも確かめる（SOCAIAGENT-1000 と同じ条件）。
	corp := map[uint]string{}
	if len(pair) > 0 {
		var companies []models.Company
		if err := r.db.Unscoped().Select("id", "corporate_number").Where("id IN ?", []uint{parentID, childID}).Find(&companies).Error; err != nil {
			return err
		}
		for _, c := range companies {
			corp[c.ID] = c.CorporateNumber
		}
	}
	var existing *models.CompanyRelation
	for i := range pair {
		p := &pair[i]
		if models.IsSeedCapitalPair(corp[derefID(p.ParentID)], corp[derefID(p.ChildID)]) {
			return nil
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
		return r.db.Save(existing).Error
	}

	relation := models.CompanyRelation{
		ParentID:     &parentID,
		ChildID:      &childID,
		RelationType: relationType,
		Ratio:        ratio,
		Description:  description,
		IsActive:     true,
	}
	return r.db.Create(&relation).Error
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
