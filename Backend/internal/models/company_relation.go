package models

import (
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// CompanyRelation 企業間の関係（資本関係・ビジネス関係）
type CompanyRelation struct {
	ID                        uint           `gorm:"primarykey" json:"id"`
	ParentID                  *uint          `gorm:"index" json:"parent_id"`                         // 親会社ID（資本関係の場合）
	ChildID                   *uint          `gorm:"index" json:"child_id"`                          // 子会社ID（資本関係の場合）
	FromID                    *uint          `gorm:"index" json:"from_id"`                           // 供給元企業ID（ビジネス関係の場合）
	ToID                      *uint          `gorm:"index" json:"to_id"`                             // 供給先企業ID（ビジネス関係の場合）
	RelationType              string         `gorm:"type:varchar(50);not null" json:"relation_type"` // 関係タイプ: capital_subsidiary, capital_affiliate, business
	Ratio                     *float64       `json:"ratio,omitempty"`                                // 出資比率（資本関係の場合）
	Description               string         `gorm:"type:text" json:"description"`                   // 関係の説明
	SourceType                string         `gorm:"type:varchar(32);not null;default:'legacy'" json:"source_type,omitempty"`
	SourceURL                 string         `gorm:"type:varchar(500);not null;default:''" json:"source_url,omitempty"`
	SourceTitle               string         `gorm:"type:varchar(255);not null;default:''" json:"source_title,omitempty"`
	SourceLocator             string         `gorm:"type:varchar(255);not null;default:''" json:"source_locator,omitempty"`
	SourceExcerpt             string         `gorm:"type:text" json:"source_excerpt,omitempty"`
	SourceAsOf                *time.Time     `gorm:"type:date" json:"source_as_of,omitempty"`
	SourceFetchedAt           *time.Time     `json:"source_fetched_at,omitempty"`
	VerificationStatus        string         `gorm:"type:varchar(16);not null;default:'legacy'" json:"verification_status,omitempty"`
	DataImportID              string         `gorm:"type:varchar(64);not null;default:''" json:"-"`
	DataImportRestoreEligible bool           `gorm:"not null;default:false" json:"-"`
	IsActive                  bool           `gorm:"default:true" json:"is_active"`
	CreatedAt                 time.Time      `json:"created_at"`
	UpdatedAt                 time.Time      `json:"updated_at"`
	DeletedAt                 gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`

	// リレーション
	Parent *Company `gorm:"foreignKey:ParentID" json:"parent,omitempty"`
	Child  *Company `gorm:"foreignKey:ChildID" json:"child,omitempty"`
	From   *Company `gorm:"foreignKey:FromID" json:"from,omitempty"`
	To     *Company `gorm:"foreignKey:ToID" json:"to,omitempty"`
}

// CompanyMarketInfo 企業の市場情報
type CompanyMarketInfo struct {
	ID          uint           `gorm:"primarykey" json:"id"`
	CompanyID   uint           `gorm:"uniqueIndex;not null" json:"company_id"`
	MarketType  string         `gorm:"type:varchar(20)" json:"market_type"` // prime, standard, growth, unlisted
	IsListed    bool           `gorm:"default:false" json:"is_listed"`
	StockCode   string         `gorm:"type:varchar(10)" json:"stock_code,omitempty"`
	MarketCap   *float64       `json:"market_cap,omitempty"`                           // 時価総額（百万円）
	ListingDate *string        `gorm:"type:varchar(20)" json:"listing_date,omitempty"` // 上場日（YYYY-MM-DD形式）
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`

	// リレーション
	Company *Company `gorm:"foreignKey:CompanyID" json:"company,omitempty"`
}

// TableName テーブル名を指定
func (CompanyRelation) TableName() string {
	return "company_relations"
}

func (CompanyMarketInfo) TableName() string {
	return "company_market_info"
}

// CompanyIDs は関係に含まれる全企業IDを返す（nil は除外）。
func (r CompanyRelation) CompanyIDs() []uint {
	ids := make([]uint, 0, 4)
	if r.ParentID != nil {
		ids = append(ids, *r.ParentID)
	}
	if r.ChildID != nil {
		ids = append(ids, *r.ChildID)
	}
	if r.FromID != nil {
		ids = append(ids, *r.FromID)
	}
	if r.ToID != nil {
		ids = append(ids, *r.ToID)
	}
	return ids
}

// InvolvesCompany は関係が指定企業IDに関わるかどうかを返す。
func (r CompanyRelation) InvolvesCompany(id uint) bool {
	return (r.ParentID != nil && *r.ParentID == id) ||
		(r.ChildID != nil && *r.ChildID == id) ||
		(r.FromID != nil && *r.FromID == id) ||
		(r.ToID != nil && *r.ToID == id)
}

// SourceRank は関係の出典の確かさを返す（SOCAIAGENT-1001）。上書きの優先順位に使う。
//   - 2: 出典を確かめた値（verification_status=verified。EDINET の有価証券報告書・確認済み CSV の取り込み）
//   - 1: 出典の手がかりがある値（下の 0 の条件のどれかを外れる行。取り込み・シードの「（出所: 公開情報）」行を含む）
//   - 0: 出典の無い値（AI 推定・旧データ）。source_type・verification_status が legacy（または空）で、
//     出典の URL・題名・位置・抜き出し・基準日・取得日時・取り込み ID がすべて空、説明がシードの末尾でない行。
//     SOCAIAGENT-1000 のデータ修正（20261216100000）が「推定」とみなす列の条件と同じ。
//     法人番号でのシード除外は列だけでは判定できないので、呼び出し側で IsSeedCapitalPair を使う。
func (r CompanyRelation) SourceRank() int {
	if r.VerificationStatus == "verified" {
		return 2
	}
	estimated := (r.SourceType == "" || r.SourceType == "legacy") &&
		(r.VerificationStatus == "" || r.VerificationStatus == "legacy") &&
		r.SourceURL == "" && r.SourceTitle == "" && r.SourceLocator == "" && r.SourceExcerpt == "" &&
		r.SourceAsOf == nil && r.SourceFetchedAt == nil && r.DataImportID == "" &&
		!strings.HasSuffix(r.Description, FactRelationDescSuffix)
	if estimated {
		return 0
	}
	return 1
}

// PublicRatio は API で返してよい出資比率を返す。出典の無い行（SourceRank 0。AI 推定・旧データ）の比率は返さない（SOCAIAGENT-1001）。
// 比率を JSON に載せる経路（公開の関係・相関図・管理の関係グラフ）は必ずここを通す。
// ponytail: 説明が書き換わったシードの行（法人番号でしか見分けられない）は 0 になり、比率を返さない。
func (r CompanyRelation) PublicRatio() *float64 {
	if r.SourceRank() == 0 {
		return nil
	}
	return r.Ratio
}

// HasConfirmedSource は確認済み・出典つき・取込・シードの関係かどうか（SourceRank > 0）を返す。
// これらの比率と説明は根拠があるので、AI 取得の保存で書き換えない（SOCAIAGENT-1000）。
func (r CompanyRelation) HasConfirmedSource() bool {
	return r.SourceRank() > 0
}

// IsSeedCapitalPair は親子の法人番号の組がシードの資本関係かを返す。説明が書き換わったシードの行を見分ける（SOCAIAGENT-1000 と同じ条件）。
func IsSeedCapitalPair(parentCorporateNumber, childCorporateNumber string) bool {
	if parentCorporateNumber == "" || childCorporateNumber == "" {
		return false
	}
	return slices.Contains(SeedCapitalRelationCorporateNumbers(), [2]string{parentCorporateNumber, childCorporateNumber})
}

// IsCapitalRelationType は資本関係（parent/child で保存・表示する）かどうかを返す。
func IsCapitalRelationType(relationType string) bool {
	return strings.HasPrefix(relationType, "capital_")
}
