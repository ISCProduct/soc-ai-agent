package repositories

import (
	domainrepo "Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/companyfields"
	"Backend/internal/models"
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

type CompanyRepository struct {
	db *gorm.DB
}

func NewCompanyRepository(db *gorm.DB) *CompanyRepository {
	return &CompanyRepository{db: db}
}

func (r *CompanyRepository) DB() *gorm.DB {
	return r.db
}

const (
	companyNameValidateLimit = 20
	companyNameSuggestLimit  = 50
)

// companyNameLikeCond は企業名の部分一致条件。エスケープ文字に '!' を使う（SOCAIAGENT-849）。
// バックスラッシュは MySQL の文字列リテラル内でそれ自体がエスケープになり、
// ESCAPE に書くと閉じ引用符まで食って構文エラーになるため使わない。
const companyNameLikeCond = "name LIKE ? ESCAPE '!'"

// escapeCompanyNameLike は LIKE のワイルドカード（% と _）とエスケープ文字を文字どおりに扱う形にする。
func escapeCompanyNameLike(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return r.Replace(s)
}

// FindAllActive アクティブな企業をページネーション付きで取得
func (r *CompanyRepository) FindAllActive(limit, offset int) ([]models.Company, error) {
	var companies []models.Company
	err := r.db.Where("is_active = ?", true).
		Order("id desc").
		Limit(limit).Offset(offset).
		Find(&companies).Error
	return companies, err
}

// companyListSelectColumns は管理画面一覧向けの軽量カラム（text 過取得を避ける）。
// description / tech_stack は不足判定に必要なため残す。
const companyListSelectColumns = "id, name, industry, location, source_type, is_provisional, data_status, " +
	"info_fetched_at, jobs_fetched_at, tech_fetched_at, relations_fetched_at, " +
	"website_url, description, tech_stack, corporate_number, created_at, updated_at"

// ListActiveFiltered は名前・公開ステータス・業界・情報充足で絞り込んだアクティブ企業を返す。
// status は "draft" / "published" / ""（指定なし=すべて）。
// industry が "__unset__" のときは業界未設定のみ。
// readiness は "ready"（主3種そろい）/ "missing"（主3種不足）/ "no_corporate_number"（法人番号未解決）/ ""。
// orderBy が "industry" のときは業界順、それ以外は id desc。
func (r *CompanyRepository) ListActiveFiltered(limit, offset int, name, status, industry, readiness, orderBy string, schoolID *uint) ([]models.Company, int64, error) {
	q := r.db.Model(&models.Company{}).Where("is_active = ?", true).Session(&gorm.Session{})
	if schoolID != nil {
		q = q.Joins("JOIN school_company_approvals ON school_company_approvals.company_id = companies.id AND school_company_approvals.school_id = ?", *schoolID)
	}
	if name = strings.TrimSpace(name); name != "" {
		q = q.Where("name LIKE ?", "%"+name+"%")
	}
	switch strings.TrimSpace(status) {
	case "draft", "published":
		q = q.Where("data_status = ?", status)
	}
	switch industry = strings.TrimSpace(industry); industry {
	case "":
		// no-op
	case "__unset__":
		q = q.Where("(industry IS NULL OR industry = '')")
	default:
		q = q.Where("industry = ?", industry)
	}
	const (
		infoReady = `(info_fetched_at IS NOT NULL AND COALESCE(description, '') <> '' AND COALESCE(website_url, '') <> '')`
		techReady = `(tech_fetched_at IS NOT NULL AND TRIM(COALESCE(tech_stack, '')) <> '' AND TRIM(COALESCE(tech_stack, '')) NOT IN ('[]', 'null', '{}'))`
		relReady  = `(relations_fetched_at IS NOT NULL)`
	)
	techRequiredSQL, techRequiredArgs := companyfields.TechRequiredIndustrySQL("industry")
	// 技術必須業界のみ techReady を要求。それ以外は会社概要+関連企業で充足とみなす。
	primaryReady := "(" + infoReady + " AND " + relReady + " AND (" + techReady + " OR NOT " + techRequiredSQL + "))"
	switch strings.TrimSpace(readiness) {
	case "ready":
		q = q.Where(primaryReady, techRequiredArgs...)
	case "missing":
		q = q.Where("NOT "+primaryReady, techRequiredArgs...)
	case "no_corporate_number":
		// 法人番号が未解決（公開APIでは基本情報のみになる）企業。運営が番号を設定するための絞り込み（SOCAIAGENT-827）
		q = q.Where("(corporate_number IS NULL OR corporate_number = '' OR CHAR_LENGTH(corporate_number) <> 13 OR corporate_number NOT REGEXP '^[0-9]{13}$')")
	}

	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order := "id desc"
	if strings.TrimSpace(orderBy) == "industry" {
		order = "CASE WHEN industry IS NULL OR industry = '' THEN 1 ELSE 0 END ASC, industry ASC, id DESC"
	}

	var companies []models.Company
	err := q.Session(&gorm.Session{}).Select(companyListSelectColumns).
		Order(order).Limit(limit).Offset(offset).Find(&companies).Error
	return companies, total, err
}

// ListActiveIndustries はアクティブ企業に設定されている業界名の重複なし一覧を返す。
func (r *CompanyRepository) ListActiveIndustries() ([]string, error) {
	var industries []string
	err := r.db.Model(&models.Company{}).
		Where("is_active = ? AND industry IS NOT NULL AND industry <> ''", true).
		Distinct().
		Order("industry ASC").
		Pluck("industry", &industries).Error
	return industries, err
}

// FindAllActiveNames アクティブ企業のIDと名前を取得（フィルタ q で部分一致）
func (r *CompanyRepository) FindAllActiveNames(q string, limit int) ([]models.CompanyName, error) {
	var names []models.CompanyName
	query := r.db.Model(&models.Company{}).Select("id, name").Where("is_active = ?", true)
	if limit <= 0 {
		limit = companyNameSuggestLimit
	}
	if q = strings.TrimSpace(q); q != "" {
		query = query.Where(companyNameLikeCond, "%"+escapeCompanyNameLike(q)+"%")
	}
	err := query.Order("name asc").Limit(limit).Find(&names).Error
	return names, err
}

// FindAllPublished 公開済み企業をページネーション付きで取得（マッチング用）
func (r *CompanyRepository) FindAllPublished(limit, offset int) ([]models.Company, error) {
	var companies []models.Company
	q := r.db.Where("is_active = ? AND data_status = ?", true, "published")
	if cond, v, ok := registryGateWhere(); ok {
		// 登記照合のゲート（SOCAIAGENT-617）。照合できていない企業をマッチングの候補にしない
		q = q.Where(cond, v)
	}
	err := q.Order("id desc").
		Limit(limit).Offset(offset).
		Find(&companies).Error
	return companies, err
}

// CountPublished 公開済み企業数を取得
func (r *CompanyRepository) CountPublished() (int64, error) {
	var count int64
	err := r.db.Model(&models.Company{}).
		Where("is_active = ? AND data_status = ?", true, "published").
		Count(&count).Error
	return count, err
}

// FindByID IDで企業を取得
func (r *CompanyRepository) FindByID(id uint) (*models.Company, error) {
	var company models.Company
	err := r.db.First(&company, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainrepo.ErrNotFound
		}
		return nil, err
	}
	return &company, nil
}

// FindByIDs は複数IDの企業をバッチ取得する。
func (r *CompanyRepository) FindByIDs(ids []uint) ([]models.Company, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var companies []models.Company
	err := r.db.Where("id IN ?", ids).Find(&companies).Error
	return companies, err
}

// FindByName 企業名で取得
func (r *CompanyRepository) FindByName(name string) (*models.Company, error) {
	var company models.Company
	err := r.db.Where("name = ?", name).First(&company).Error
	if err != nil {
		return nil, err
	}
	return &company, nil
}

// FindByCorporateNumber 法人番号で企業を取得
func (r *CompanyRepository) FindByCorporateNumber(corporateNumber string) (*models.Company, error) {
	var company models.Company
	err := r.db.Where("corporate_number = ?", corporateNumber).First(&company).Error
	if err != nil {
		return nil, err
	}
	return &company, nil
}

// FillCorporateNumberIfEmpty は法人番号が空のときだけ、その列だけを書き込む。
// 行全体を保存（Save）すると、読んでから書くまでの間の他の更新を古い値で戻してしまうため、条件付きの UPDATE にする。
func (r *CompanyRepository) FillCorporateNumberIfEmpty(ctx context.Context, id uint, corporateNumber string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.Company{}).
		Where("id = ? AND (corporate_number = '' OR corporate_number IS NULL)", id).
		Update("corporate_number", corporateNumber)
	return res.RowsAffected > 0, res.Error
}

// SaveRegistryCheck は登記照合の結果（SOCAIAGENT-617）を、照合の列だけに書き込む。
// 照合に使った法人番号のままの企業だけを更新する（照合の間に法人番号が直されたら、古い結果で上書きしない）。
// checkedAt を渡すのは商号が一致したときだけ（法人種別・閉鎖日・確認日時も書く。cmd/update-registry-status と同じ3列）。
// nil なら照合の状態だけを書く。
func (r *CompanyRepository) SaveRegistryCheck(
	ctx context.Context, id uint, corporateNumber, status, kind string, closedOn, checkedAt *time.Time,
) (bool, error) {
	updates := map[string]any{"registry_status": status}
	if checkedAt != nil {
		updates["corporate_kind"] = kind
		updates["registry_closed_on"] = closedOn
		updates["registry_checked_at"] = checkedAt
	}
	res := r.db.WithContext(ctx).Model(&models.Company{}).
		Where("id = ? AND corporate_number = ?", id, corporateNumber).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

// ResetRegistryStatus は法人番号の無い企業を未照合に戻す（照合済みのあとに法人番号が消された企業を出し続けないため）。
func (r *CompanyRepository) ResetRegistryStatus(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&models.Company{}).
		Where("id = ? AND registry_status <> ?", id, models.RegistryStatusUnverified).
		Where("(corporate_number = '' OR corporate_number IS NULL)").
		Update("registry_status", models.RegistryStatusUnverified).Error
}

// GetWeightProfile 企業の重視度プロファイルを取得
func (r *CompanyRepository) GetWeightProfile(companyID uint, jobPositionID *uint) (*models.CompanyWeightProfile, error) {
	var profile models.CompanyWeightProfile
	query := r.db.Where("company_id = ?", companyID)

	if jobPositionID != nil {
		query = query.Where("job_position_id = ?", *jobPositionID)
	} else {
		query = query.Where("job_position_id IS NULL")
	}

	err := query.First(&profile).Error
	if err != nil {
		return nil, err
	}
	return &profile, nil
}

// GetWeightProfilesByCompanyIDs は会社単位プロファイル（job_position_id IS NULL）を一括取得する。
func (r *CompanyRepository) GetWeightProfilesByCompanyIDs(companyIDs []uint) (map[uint]*models.CompanyWeightProfile, error) {
	out := make(map[uint]*models.CompanyWeightProfile, len(companyIDs))
	if len(companyIDs) == 0 {
		return out, nil
	}
	var profiles []models.CompanyWeightProfile
	err := r.db.Where("company_id IN ? AND job_position_id IS NULL", companyIDs).Find(&profiles).Error
	if err != nil {
		return nil, err
	}
	for i := range profiles {
		out[profiles[i].CompanyID] = &profiles[i]
	}
	return out, nil
}

// Create 企業を作成
func (r *CompanyRepository) Create(company *models.Company) error {
	return r.db.Create(company).Error
}

// Update 企業情報を更新
func (r *CompanyRepository) Update(company *models.Company) error {
	return r.db.Save(company).Error
}

// FindJobPositionByCompanyAndTitle 企業IDと職種タイトルで募集職種を取得
func (r *CompanyRepository) FindJobPositionByCompanyAndTitle(companyID uint, title string) (*models.CompanyJobPosition, error) {
	var position models.CompanyJobPosition
	err := r.db.Where("company_id = ? AND title = ?", companyID, title).First(&position).Error
	if err != nil {
		return nil, err
	}
	return &position, nil
}

// FindJobPositionByID 募集職種をIDで取得
func (r *CompanyRepository) FindJobPositionByID(id uint) (*models.CompanyJobPosition, error) {
	var position models.CompanyJobPosition
	err := r.db.First(&position, id).Error
	if err != nil {
		return nil, err
	}
	return &position, nil
}

// CreateJobPosition 募集職種を作成
func (r *CompanyRepository) CreateJobPosition(position *models.CompanyJobPosition) error {
	db := r.db
	if position.JobCategoryID == 0 {
		db = db.Omit("JobCategoryID")
	}
	return db.Create(position).Error
}

// UpdateJobPosition 募集職種を更新
func (r *CompanyRepository) UpdateJobPosition(position *models.CompanyJobPosition) error {
	db := r.db.Omit("Company", "JobCategory")
	if position.JobCategoryID == 0 {
		// FK: job_category_id=0 は不正。未設定は NULL のまま維持する
		db = db.Omit("JobCategoryID")
	}
	return db.Save(position).Error
}

// DeleteJobPosition は募集職種を論理削除する。
//
// company_job_positions は deleted_at を持つ。物理削除すると
// マッチや学校の個別停止が外部キーで失敗するため、deleted_at を立てて
// 一覧と学生向け公開から外す。
func (r *CompanyRepository) DeleteJobPosition(id uint) error {
	return r.db.Delete(&models.CompanyJobPosition{}, id).Error
}

// FindJobPositionsByCompany 企業の公開済み募集職種を取得（公開ユーザー向け）
func (r *CompanyRepository) FindJobPositionsByCompany(companyID uint) ([]models.CompanyJobPosition, error) {
	var positions []models.CompanyJobPosition
	err := r.db.Where("company_id = ? AND is_active = ? AND data_status = ?", companyID, true, "published").
		Preload("JobCategory").
		Find(&positions).Error
	return positions, err
}

// ListJobPositions は求人一覧を返す。schoolID が非nilの場合は学校ごとの掲載承認リストで絞り込む。
func (r *CompanyRepository) ListJobPositions(companyID, schoolID *uint, limit int) ([]models.CompanyJobPosition, error) {
	return r.ListJobPositionsPage(context.Background(), companyID, schoolID, limit, 0)
}

// ListJobPositionsPage は offset 件目から limit 件を新しい順に返す。
func (r *CompanyRepository) ListJobPositionsPage(ctx context.Context, companyID, schoolID *uint, limit, offset int) ([]models.CompanyJobPosition, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var positions []models.CompanyJobPosition
	query := r.db.WithContext(ctx).Preload("JobCategory").Preload("Company")
	if companyID != nil {
		query = query.Where("company_id = ?", *companyID)
	}
	if schoolID != nil {
		query = query.
			Joins("JOIN school_company_approvals ON school_company_approvals.company_id = company_job_positions.company_id AND school_company_approvals.school_id = ?", *schoolID).
			// 学校ごとに個別停止された求人を除外する（#1508）。
			Joins("LEFT JOIN school_job_suppressions ON school_job_suppressions.job_position_id = company_job_positions.id AND school_job_suppressions.school_id = ?", *schoolID).
			Where("school_job_suppressions.id IS NULL")
	}
	// 作成日時が同じ行が offset をまたぐと、id が無い並びでは重複や取りこぼしが起きる。
	err := query.Order("company_job_positions.created_at DESC, company_job_positions.id DESC").Offset(offset).Limit(limit).Find(&positions).Error
	return positions, err
}

// CreateOrUpdateWeightProfile 重視度プロファイルを作成または更新
func (r *CompanyRepository) CreateOrUpdateWeightProfile(profile *models.CompanyWeightProfile) error {
	var existing models.CompanyWeightProfile
	query := r.db.Where("company_id = ?", profile.CompanyID)

	if profile.JobPositionID != nil {
		query = query.Where("job_position_id = ?", *profile.JobPositionID)
	} else {
		query = query.Where("job_position_id IS NULL")
	}

	err := query.First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 新規作成
		return r.db.Create(profile).Error
	} else if err != nil {
		return err
	}

	// 更新（created_atはDBの値を引き継ぐ）
	profile.ID = existing.ID
	profile.CreatedAt = existing.CreatedAt
	return r.db.Save(profile).Error
}

// CountWeightProfiles 企業の重視度プロファイル件数を取得
func (r *CompanyRepository) CountWeightProfiles() (int64, error) {
	var count int64
	err := r.db.Model(&models.CompanyWeightProfile{}).Count(&count).Error
	return count, err
}

// CountPublishedWithoutWeightProfile は公開中なのに会社単位プロファイル
// （job_position_id IS NULL）を持たない企業数を返す（#1380）。
//
// 公開判定は CountPublished / FindAllPublished と同じ条件にする。
// ここがずれると「マッチング対象から外れた企業数」が実態と合わなくなる。
func (r *CompanyRepository) CountPublishedWithoutWeightProfile() (int64, error) {
	var count int64
	err := r.db.Model(&models.Company{}).
		Where("is_active = ? AND data_status = ?", true, "published").
		Where("NOT EXISTS (?)",
			r.db.Model(&models.CompanyWeightProfile{}).
				Select("1").
				Where("company_weight_profiles.company_id = companies.id").
				Where("company_weight_profiles.job_position_id IS NULL"),
		).
		Count(&count).Error
	return count, err
}

// ListPublishedL1WarmCandidates は L1 未充足の公開企業を返す。
func (r *CompanyRepository) ListPublishedL1WarmCandidates(limit int, infoTTL time.Duration) ([]models.CompanyL1WarmRow, error) {
	if limit <= 0 {
		limit = 100
	}
	cutoff := time.Now().Add(-infoTTL)
	var rows []models.CompanyL1WarmRow
	err := r.db.Raw(`
SELECT
  c.*,
  CASE WHEN p.id IS NULL THEN 0 ELSE 1 END AS has_weight_profile
FROM companies c
LEFT JOIN company_weight_profiles p
  ON p.company_id = c.id AND p.job_position_id IS NULL
WHERE c.is_active = ?
  AND c.data_status = ?
  AND (
    c.info_fetched_at IS NULL
    OR c.info_fetched_at < ?
    OR p.id IS NULL
  )
ORDER BY c.id ASC
LIMIT ?
`, true, "published", cutoff, limit).Scan(&rows).Error
	return rows, err
}

// CountL1Coverage は公開カタログの L1 充足統計を返す。
func (r *CompanyRepository) CountL1Coverage(infoTTL time.Duration) (*models.L1CoverageStats, error) {
	cutoff := time.Now().Add(-infoTTL)
	stats := &models.L1CoverageStats{}
	if err := r.db.Model(&models.Company{}).
		Where("is_active = ? AND data_status = ?", true, "published").
		Count(&stats.PublishedTotal).Error; err != nil {
		return nil, err
	}
	if err := r.db.Model(&models.Company{}).
		Where("is_active = ? AND data_status = ? AND info_fetched_at IS NOT NULL AND info_fetched_at >= ?", true, "published", cutoff).
		Count(&stats.InfoFresh).Error; err != nil {
		return nil, err
	}
	if err := r.db.Raw(`
SELECT COUNT(DISTINCT c.id)
FROM companies c
INNER JOIN company_weight_profiles p
  ON p.company_id = c.id AND p.job_position_id IS NULL
WHERE c.is_active = ? AND c.data_status = ?
`, true, "published").Scan(&stats.HasProfile).Error; err != nil {
		return nil, err
	}
	if err := r.db.Raw(`
SELECT COUNT(*)
FROM companies c
LEFT JOIN company_weight_profiles p
  ON p.company_id = c.id AND p.job_position_id IS NULL
WHERE c.is_active = ?
  AND c.data_status = ?
  AND (
    c.info_fetched_at IS NULL
    OR c.info_fetched_at < ?
    OR p.id IS NULL
  )
`, true, "published", cutoff).Scan(&stats.NeedsWarm).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// ListActiveMissingFetchCandidates は info/jobs/tech/relations のいずれかが未取得または TTL 切れのアクティブ企業を返す。
// primaryOnly=true のときは求人不足だけを理由に候補へ入れない（まとめて取得の主3種モード用）。
// 公開企業を優先し、不足埋めバッチ（#633）で使う。
func (r *CompanyRepository) ListActiveMissingFetchCandidates(limit int, primaryOnly bool) ([]models.Company, error) {
	if limit <= 0 {
		limit = 60
	}
	now := time.Now()
	infoCutoff := now.Add(-companyfetch.TTLInfo)
	jobsCutoff := now.Add(-companyfetch.TTLJobs)
	techCutoff := now.Add(-companyfetch.TTLTech)
	relCutoff := now.Add(-companyfetch.TTLRelations)

	techRequiredSQL, techRequiredArgs := companyfields.TechRequiredIndustrySQL("industry")
	primaryCond := `
		info_fetched_at IS NULL OR info_fetched_at < ? OR TRIM(COALESCE(description, '')) = '' OR TRIM(COALESCE(website_url, '')) = ''
		OR (
			(` + techRequiredSQL + `)
			AND (
				tech_fetched_at IS NULL OR tech_fetched_at < ?
				OR TRIM(COALESCE(tech_stack, '')) = ''
				OR TRIM(COALESCE(tech_stack, '')) IN ('[]', 'null', '{}')
			)
		)
		OR relations_fetched_at IS NULL OR relations_fetched_at < ?
		OR (
			NOT EXISTS (
				SELECT 1 FROM company_relations cr
				WHERE cr.deleted_at IS NULL AND cr.is_active = 1 AND (
					cr.parent_id = companies.id OR cr.child_id = companies.id
					OR cr.from_id = companies.id OR cr.to_id = companies.id
				)
			)
			AND NOT EXISTS (
				SELECT 1 FROM company_market_info mi
				WHERE mi.company_id = companies.id AND mi.deleted_at IS NULL
				AND (
					mi.is_listed = 1
					OR TRIM(COALESCE(mi.stock_code, '')) <> ''
					OR LOWER(TRIM(COALESCE(mi.market_type, ''))) IN ('prime', 'standard', 'growth')
				)
			)
		)
	`
	args := []any{infoCutoff}
	args = append(args, techRequiredArgs...)
	args = append(args, techCutoff, relCutoff)
	whereSQL := primaryCond
	if !primaryOnly {
		whereSQL = primaryCond + `
			OR jobs_fetched_at IS NULL OR jobs_fetched_at < ?
			OR NOT EXISTS (
				SELECT 1 FROM company_job_positions jp
				WHERE jp.company_id = companies.id AND jp.deleted_at IS NULL
			)
		`
		args = append(args, jobsCutoff)
	}

	var companies []models.Company
	err := r.db.Where("is_active = ?", true).
		Where(whereSQL, args...).
		Order("CASE WHEN data_status = 'published' THEN 0 ELSE 1 END, id ASC").
		Limit(limit).
		Find(&companies).Error
	return companies, err
}

// CountPublishedJobPositions は企業の公開中の求人数を返す（#1320）。
//
// 公開判定は FindJobPositionsByCompany と同じ条件にする。
// ここだけ条件がずれると「ダッシュボードには出るのに学生側に見えない」
// という食い違いになる。
func (r *CompanyRepository) CountPublishedJobPositions(companyID uint) (int64, error) {
	if companyID == 0 {
		return 0, gorm.ErrInvalidValue
	}
	var n int64
	err := r.db.Model(&models.CompanyJobPosition{}).
		Where("company_id = ? AND is_active = ? AND data_status = ?", companyID, true, "published").
		Count(&n).Error
	return n, err
}
