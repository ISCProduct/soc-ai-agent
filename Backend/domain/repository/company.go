package repository

import (
	"Backend/internal/models"
	"context"
	"time"
)

// CompanyRelationQueryRepository は企業関係情報の読み取り専用インターフェース。
// CompanyRelationController で使用する。
type CompanyRelationQueryRepository interface {
	GetByCompanyID(companyID uint) ([]models.CompanyRelation, error)
	GetAll() ([]models.CompanyRelation, error)
	GetMarketInfoByCompanyID(companyID uint) (*models.CompanyMarketInfo, error)
	GetAllMarketInfo() ([]models.CompanyMarketInfo, error)
	GetJobPositionsByCompany(companyID uint) ([]models.CompanyJobPosition, error)
	GetCompaniesFiltered(limit, offset int, industry, name, tech string) ([]models.Company, int64, error)
	GetCorrelationCompaniesFiltered(ctx context.Context, limit, offset int, name string) ([]models.Company, int64, error)
	GetCompanyByID(id uint) (*models.Company, error)
}

// CompanyRepository は企業情報の永続化インターフェース。
type CompanyRepository interface {
	FindAllActive(limit, offset int) ([]models.Company, error)
	FindAllActiveNames(q string, limit int) ([]models.CompanyName, error)
	// ListActiveFiltered は名前・公開ステータス・業界・情報充足で絞り込んだアクティブ企業一覧と総件数を返す。
	// industry が "__unset__" のときは業界未設定のみ。readiness は "ready" / "missing" / ""。
	// orderBy は "industry" のとき業界順、それ以外は id desc。
	// schoolID が非nilの場合は学校ごとの掲載承認リスト(school_company_approvals)で絞り込む。
	ListActiveFiltered(limit, offset int, name, status, industry, readiness, orderBy string, schoolID *uint) ([]models.Company, int64, error)
	// ListActiveIndustries はアクティブ企業に付いている業界名の重複なし一覧を返す。
	ListActiveIndustries() ([]string, error)
	FindAllPublished(limit, offset int) ([]models.Company, error)
	CountPublished() (int64, error)
	FindByID(id uint) (*models.Company, error)
	FindByIDs(ids []uint) ([]models.Company, error)
	FindByName(name string) (*models.Company, error)
	FindByCorporateNumber(corporateNumber string) (*models.Company, error)
	GetWeightProfile(companyID uint, jobPositionID *uint) (*models.CompanyWeightProfile, error)
	// GetWeightProfilesByCompanyIDs は企業ID群の会社単位プロファイル（job_position_id IS NULL）を一括取得する。
	GetWeightProfilesByCompanyIDs(companyIDs []uint) (map[uint]*models.CompanyWeightProfile, error)
	Create(company *models.Company) error
	Update(company *models.Company) error
	// SaveFetchedInfo は企業情報の取得結果のうち、変わった項目（fields: field_sources のキー）と取得の記録だけを書く。
	// 書く時点で取得元が企業の自己申告（company）の項目は書かない（SOCAIAGENT-957）。
	SaveFetchedInfo(ctx context.Context, company *models.Company, fields []string) error
	FindJobPositionByCompanyAndTitle(companyID uint, title string) (*models.CompanyJobPosition, error)
	FindJobPositionByID(id uint) (*models.CompanyJobPosition, error)
	CreateJobPosition(position *models.CompanyJobPosition) error
	UpdateJobPosition(position *models.CompanyJobPosition) error
	FindJobPositionsByCompany(companyID uint) ([]models.CompanyJobPosition, error)
	// schoolID が非nilの場合は学校ごとの掲載承認リスト(school_company_approvals)で絞り込む。
	ListJobPositions(companyID, schoolID *uint, limit int) ([]models.CompanyJobPosition, error)
	// ListJobPositionsPage は offset 件目から limit 件。並びは ListJobPositions と同じ（新しい順）。
	ListJobPositionsPage(ctx context.Context, companyID, schoolID *uint, limit, offset int) ([]models.CompanyJobPosition, error)
	CreateOrUpdateWeightProfile(profile *models.CompanyWeightProfile) error
	CountWeightProfiles() (int64, error)
	// CountPublishedWithoutWeightProfile は公開中で会社単位プロファイルを持たない企業数を返す（#1380）。
	CountPublishedWithoutWeightProfile() (int64, error)
	ListPublishedL1WarmCandidates(limit int, infoTTL time.Duration) ([]models.CompanyL1WarmRow, error)
	CountL1Coverage(infoTTL time.Duration) (*models.L1CoverageStats, error)
	// ListActiveMissingFetchCandidates は基本情報/求人/Tech/関係のいずれかが不足しているアクティブ企業を返す。
	// primaryOnly=true のときは求人条件を除外し、主3種（基本・技術・関係）のみで候補を取る。
	ListActiveMissingFetchCandidates(limit int, primaryOnly bool) ([]models.Company, error)
}

// CompanyRelationRepository は企業間関係の永続化インターフェース。
type CompanyRelationRepository interface {
	UpsertBusinessRelation(fromID, toID uint, relationType, description string) error
	// UpsertCapitalRelation は資本関係を parent_id/child_id で保存する（資本図表示用）。
	// 出典のある行に守られて書かなかったときは false を返す（件数に数えない。SOCAIAGENT-1001）。
	UpsertCapitalRelation(parentID, childID uint, relationType string, ratio *float64, description string) (bool, error)
	GetRelationsByCompanyID(companyID uint) ([]models.CompanyRelation, error)
	GetRelationsByCompanyIDs(companyIDs []uint) ([]models.CompanyRelation, error)
	GetMarketInfoByCompanyID(companyID uint) (*models.CompanyMarketInfo, error)
	GetMarketInfoByCompanyIDs(companyIDs []uint) (map[uint]*models.CompanyMarketInfo, error)
	UpsertMarketInfo(info *models.CompanyMarketInfo) error
}

// CompanyBusinessTagRepository は企業の事業タグ（SOCAIAGENT-717）の永続化インターフェース。
type CompanyBusinessTagRepository interface {
	// ListAll は共通のタグ一覧を名前順で返す。
	ListAll(ctx context.Context) ([]models.BusinessTag, error)
	// NamesByCompanyIDs は企業ごとのタグ名を名前順で返す。タグの無い企業はキーを持たない。
	NamesByCompanyIDs(ctx context.Context, companyIDs []uint) (map[uint][]string, error)
	// ReplaceForCompany は企業のタグを names で丸ごと置き換える。一覧に無い名前は作る。
	// names は models.NormalizeBusinessTagNames を通したものを渡す。
	ReplaceForCompany(ctx context.Context, companyID uint, names []string) error
}

// CompanyPopularityRepository は企業人気情報の永続化インターフェース。
type CompanyPopularityRepository interface {
	Create(record *models.CompanyPopularityRecord) error
	ListByCompany(companyID uint, limit int) ([]models.CompanyPopularityRecord, error)
}

// GBizInfoRepository は gBizINFO データの永続化インターフェース。
type GBizInfoRepository interface {
	UpsertProfile(profile *models.GBizCompanyProfile) error
	ReplaceProcurements(companyID uint, rows []models.GBizProcurement) error
	ReplaceSubsidies(companyID uint, rows []models.GBizSubsidy) error
	ReplaceFinances(companyID uint, rows []models.GBizFinance) error
	UpsertWorkplace(workplace *models.GBizWorkplace) error
}

// CompanyResearchRepository は企業研究AIの材料（文章と数字）を読み書きする（SOCAIAGENT-724）。
type CompanyResearchRepository interface {
	// UpsertDocument は (company_id, source_type, source_ref) で1行に保つ。
	// 本文のハッシュが前と同じなら何も書かず false を返す（呼び出し側は RAG への登録を省ける）。
	UpsertDocument(ctx context.Context, doc *models.CompanyDocument) (changed bool, err error)
	ListDocuments(ctx context.Context, companyID uint) ([]models.CompanyDocument, error)
	// UpsertFacts は (company_id, field, source_type) で1行に保つ。
	UpsertFacts(ctx context.Context, facts []models.CompanyFact) error
	ListFacts(ctx context.Context, companyID uint) ([]models.CompanyFact, error)
	// ListDocumentsToIndex / MarkIndexed は RAG への登録ジョブが使う（SOCAIAGENT-725）。
	ListDocumentsToIndex(ctx context.Context, limit int) ([]models.CompanyDocument, error)
	MarkIndexed(ctx context.Context, docs []models.CompanyDocument, at time.Time) error
}
