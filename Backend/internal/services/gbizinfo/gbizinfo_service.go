package gbizinfo

import (
	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/houjinbangou"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type GBizInfoService struct {
	baseURL       string
	token         string
	client        *http.Client
	repo          repository.GBizInfoRepository
	companyRepo   repository.CompanyRepository
	relationRepo  repository.CompanyRelationRepository
	detailFetcher CompanyDetailFetcher
	numberFinder  *houjinbangou.Client
}

// CompanyDetailFetcher は関連企業として新規作成した会社の詳細情報(業種・住所・URL等)を
// 取得・保存する。company.CompanyInfoFetcher が実装する(company側から注入する。
// gbizinfoパッケージはcompanyパッケージをimportできない循環依存のため、最小限の
// インターフェースをここで宣言する)。
type CompanyDetailFetcher interface {
	FetchAndSaveDetails(ctx context.Context, companyID uint) error
}

// SetDetailFetcher は関連企業の詳細情報を充填するfetcherを注入する(未設定なら空データのまま)。
func (s *GBizInfoService) SetDetailFetcher(f CompanyDetailFetcher) {
	if s != nil {
		s.detailFetcher = f
	}
}

// SetCorporateNumberFinder は国税庁 法人番号システムのクライアントを注入する。
// gBizINFO は法人番号が無いと何も引けないため、未設定の企業をここで補う。
// 未注入でも動作は変わらない(法人番号が無い企業は従来どおり同期失敗になる)。
func (s *GBizInfoService) SetCorporateNumberFinder(c *houjinbangou.Client) {
	if s != nil {
		s.numberFinder = c
	}
}

// ensureCorporateNumber は法人番号が未設定の企業について、国税庁APIで商号から特定して保存する。
// 特定できなければ空文字を返す(呼び出し側が従来どおり同期失敗として扱う)。
//
// 会社名が同じ別法人は実在するため、一意に決まらない場合は何も書かない。
// 誤った法人番号を入れると、以降の同期でまるごと別会社の情報に上書きされる。
func (s *GBizInfoService) ensureCorporateNumber(ctx context.Context, company *models.Company) string {
	if s.numberFinder == nil || !s.numberFinder.Enabled() {
		return ""
	}

	corp, err := s.numberFinder.ResolveCorporateNumber(ctx, company.Name, company.Location)
	if err != nil {
		slog.Warn("法人番号の特定に失敗しました", "company_id", company.ID, "error", err)
		return ""
	}
	if corp == nil {
		slog.Info("法人番号を一意に特定できませんでした", "company_id", company.ID, "name", company.Name)
		return ""
	}

	company.CorporateNumber = corp.CorporateNumber
	if err := s.companyRepo.Update(company); err != nil {
		slog.Warn("法人番号の保存に失敗しました", "company_id", company.ID, "error", err)
		return ""
	}
	slog.Info("法人番号を特定しました",
		"company_id", company.ID, "name", company.Name, "corporate_number", corp.CorporateNumber)
	return corp.CorporateNumber
}

type GBizSearchResult struct {
	CorporateNumber string `json:"corporate_number"`
	Name            string `json:"name"`
	Location        string `json:"location"`
	CompanyURL      string `json:"company_url"`
	EmployeeNumber  int    `json:"employee_number"`
}

func (s *GBizInfoService) SearchByName(ctx context.Context, name string) ([]GBizSearchResult, error) {
	if s == nil || s.baseURL == "" || s.token == "" {
		return nil, errors.New("gbizinfo service is not configured")
	}
	var resp gbizProfileResponse
	path := "/v1/hojin?name=" + url.QueryEscape(name) + "&limit=10"
	if err := s.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	results := make([]GBizSearchResult, 0, len(resp.HojinInfos))
	for _, info := range resp.HojinInfos {
		results = append(results, GBizSearchResult{
			CorporateNumber: info.CorporateNumber,
			Name:            info.Name,
			Location:        info.Location,
			CompanyURL:      info.CompanyURL,
			EmployeeNumber:  info.EmployeeNumber,
		})
	}
	return results, nil
}

type GBizSyncResult struct {
	CompanyID        uint   `json:"company_id"`
	CorporateNumber  string `json:"corporate_number"`
	Status           string `json:"status"`
	Message          string `json:"message"`
	ProfileUpdated   bool   `json:"profile_updated"`
	ProcurementCount int    `json:"procurement_count"`
	SubsidyCount     int    `json:"subsidy_count"`
	FinanceCount     int    `json:"finance_count"`
	WorkplaceUpdated bool   `json:"workplace_updated"`
}

func NewGBizInfoService(cfg *config.Config, repo repository.GBizInfoRepository, companyRepo repository.CompanyRepository, relationRepo repository.CompanyRelationRepository) *GBizInfoService {
	baseURL := strings.TrimRight(cfg.GBizInfoBaseURL, "/")
	return &GBizInfoService{
		baseURL:      baseURL,
		token:        cfg.GBizInfoToken,
		client:       &http.Client{Timeout: 15 * time.Second},
		repo:         repo,
		companyRepo:  companyRepo,
		relationRepo: relationRepo,
	}
}

func (s *GBizInfoService) SyncCompany(ctx context.Context, companyID uint) (*GBizSyncResult, error) {
	if s == nil {
		return nil, errors.New("gbizinfo service is not configured")
	}
	company, err := s.companyRepo.FindByID(companyID)
	if err != nil {
		return nil, err
	}
	corporateNumber := strings.TrimSpace(company.CorporateNumber)
	if corporateNumber == "" {
		// 商号から国税庁APIで引けることがある。引けたらそのまま同期を続行する。
		corporateNumber = s.ensureCorporateNumber(ctx, company)
	}
	if corporateNumber == "" {
		return s.syncFailed(company, "corporate_number is required")
	}
	if s.baseURL == "" || s.token == "" {
		return s.syncFailed(company, "GBizInfo API configuration is missing")
	}

	profile, err := s.fetchProfile(ctx, corporateNumber)
	if err != nil {
		return s.syncFailed(company, err.Error())
	}
	procurements, err := s.fetchProcurements(ctx, corporateNumber, company.ID)
	if err != nil {
		return s.syncFailed(company, err.Error())
	}
	subsidies, err := s.fetchSubsidies(ctx, corporateNumber, company.ID)
	if err != nil {
		return s.syncFailed(company, err.Error())
	}
	finances, err := s.fetchFinances(ctx, corporateNumber, company.ID)
	if err != nil {
		return s.syncFailed(company, err.Error())
	}
	workplace, err := s.fetchWorkplace(ctx, corporateNumber, company.ID)
	if err != nil {
		return s.syncFailed(company, err.Error())
	}

	now := time.Now()
	profile.CompanyID = company.ID
	profile.CorporateNumber = corporateNumber
	profile.SourceFetchedAt = now
	if err := s.repo.UpsertProfile(profile); err != nil {
		return s.syncFailed(company, err.Error())
	}
	if err := s.repo.ReplaceProcurements(company.ID, procurements); err != nil {
		return s.syncFailed(company, err.Error())
	}
	if err := s.repo.ReplaceSubsidies(company.ID, subsidies); err != nil {
		return s.syncFailed(company, err.Error())
	}
	if err := s.repo.ReplaceFinances(company.ID, finances); err != nil {
		return s.syncFailed(company, err.Error())
	}
	workplaceUpdated := false
	if workplace != nil {
		if err := s.repo.UpsertWorkplace(workplace); err != nil {
			return s.syncFailed(company, err.Error())
		}
		workplaceUpdated = true
	}
	if err := s.updateBusinessRelations(ctx, company, procurements, subsidies); err != nil {
		return s.syncFailed(company, err.Error())
	}

	applyGBizProfile(company, profile)
	company.GBizLastSyncedAt = &now
	company.GBizSyncStatus = "success"
	company.GBizSyncMessage = ""
	if err := s.companyRepo.Update(company); err != nil {
		return nil, err
	}

	return &GBizSyncResult{
		CompanyID:        company.ID,
		CorporateNumber:  corporateNumber,
		Status:           "success",
		Message:          "synced",
		ProfileUpdated:   true,
		ProcurementCount: len(procurements),
		SubsidyCount:     len(subsidies),
		FinanceCount:     len(finances),
		WorkplaceUpdated: workplaceUpdated,
	}, nil
}

func (s *GBizInfoService) syncFailed(company *models.Company, message string) (*GBizSyncResult, error) {
	now := time.Now()
	company.GBizLastSyncedAt = &now
	company.GBizSyncStatus = "failed"
	company.GBizSyncMessage = message
	// 同期の失敗はこのあと返す。記録できないと画面に前回の状態が出たままになるので、
	// 記録の失敗もログで分かるようにする（#2002）
	if err := s.companyRepo.Update(company); err != nil {
		log.Printf("[GBizInfo] failed to record sync failure company_id=%d (sync error: %s): %v", company.ID, message, err) // logpolicy:ok gBizINFO の同期エラーの文言で、学生の入力を含まない
	}
	return &GBizSyncResult{
		CompanyID:       company.ID,
		CorporateNumber: company.CorporateNumber,
		Status:          "failed",
		Message:         message,
	}, errors.New(message)
}

func (s *GBizInfoService) fetchProfile(ctx context.Context, corporateNumber string) (*models.GBizCompanyProfile, error) {
	var resp gbizProfileResponse
	if err := s.get(ctx, "/v1/hojin/"+corporateNumber, &resp); err != nil {
		return nil, err
	}
	if len(resp.HojinInfos) == 0 {
		return nil, errors.New("gbizinfo: profile not found")
	}
	info := resp.HojinInfos[0]
	return &models.GBizCompanyProfile{
		CorporateNumber: info.CorporateNumber,
		Name:            info.Name,
		NameKana:        info.Kana,
		Location:        info.Location,
		PostalCode:      info.PostalCode,
		Representative:  info.RepresentativeName,
		CapitalStock:    info.CapitalStock,
		EmployeeNumber:  info.EmployeeNumber,
		DateEstablished: info.DateOfEstablishment,
		CompanyURL:      info.CompanyURL,
		BusinessSummary: info.BusinessSummary,
		UpdateDate:      info.UpdateDate,
	}, nil
}

func (s *GBizInfoService) fetchProcurements(ctx context.Context, corporateNumber string, companyID uint) ([]models.GBizProcurement, error) {
	var resp gbizProcurementResponse
	if err := s.get(ctx, "/v1/hojin/"+corporateNumber+"/procurement", &resp); err != nil {
		return nil, err
	}
	if len(resp.HojinInfos) == 0 {
		return nil, nil
	}
	info := resp.HojinInfos[0]
	rows := make([]models.GBizProcurement, 0, len(info.Procurement))
	for _, item := range info.Procurement {
		rows = append(rows, models.GBizProcurement{
			CompanyID:             companyID,
			CorporateNumber:       corporateNumber,
			Title:                 strings.TrimSpace(item.Title),
			DateOfOrder:           item.DateOfOrder,
			Amount:                item.Amount,
			GovernmentDepartments: strings.TrimSpace(item.GovernmentDepartments),
			JointSignatures:       marshalJointSignatures(item.JointSignatures),
		})
	}
	return rows, nil
}

func (s *GBizInfoService) fetchSubsidies(ctx context.Context, corporateNumber string, companyID uint) ([]models.GBizSubsidy, error) {
	var resp gbizSubsidyResponse
	if err := s.get(ctx, "/v1/hojin/"+corporateNumber+"/subsidy", &resp); err != nil {
		return nil, err
	}
	if len(resp.HojinInfos) == 0 {
		return nil, nil
	}
	info := resp.HojinInfos[0]
	rows := make([]models.GBizSubsidy, 0, len(info.Subsidy))
	for _, item := range info.Subsidy {
		rows = append(rows, models.GBizSubsidy{
			CompanyID:             companyID,
			CorporateNumber:       corporateNumber,
			Title:                 strings.TrimSpace(item.Title),
			DateOfApproval:        item.DateOfApproval,
			Amount:                item.Amount,
			GovernmentDepartments: strings.TrimSpace(item.GovernmentDepartments),
			Target:                strings.TrimSpace(item.Target),
			Note:                  strings.TrimSpace(item.Note),
			JointSignatures:       marshalJointSignatures(item.JointSignatures),
		})
	}
	return rows, nil
}

func (s *GBizInfoService) fetchFinances(ctx context.Context, corporateNumber string, companyID uint) ([]models.GBizFinance, error) {
	var resp gbizFinanceResponse
	if err := s.get(ctx, "/v1/hojin/"+corporateNumber+"/finance", &resp); err != nil {
		return nil, err
	}
	if len(resp.HojinInfos) == 0 {
		return nil, nil
	}
	info := resp.HojinInfos[0]
	rows := make([]models.GBizFinance, 0, len(info.Finance.ManagementIndex))
	for _, item := range info.Finance.ManagementIndex {
		rows = append(rows, models.GBizFinance{
			CompanyID:       companyID,
			CorporateNumber: corporateNumber,
			Period:          item.Period,
			NetSales:        item.NetSales,
			NetIncomeLoss:   item.NetIncomeLoss,
			TotalAssets:     item.TotalAssets,
			NetAssets:       item.NetAssets,
			AccountingStd:   strings.TrimSpace(info.Finance.AccountingStandards),
			FiscalYearCover: strings.TrimSpace(info.Finance.FiscalYearCoverPage),
		})
	}
	return rows, nil
}

func (s *GBizInfoService) fetchWorkplace(ctx context.Context, corporateNumber string, companyID uint) (*models.GBizWorkplace, error) {
	var resp gbizWorkplaceResponse
	if err := s.get(ctx, "/v1/hojin/"+corporateNumber+"/workplace", &resp); err != nil {
		return nil, err
	}
	if len(resp.HojinInfos) == 0 {
		return nil, nil
	}
	info := resp.HojinInfos[0]
	return &models.GBizWorkplace{
		CompanyID:                         companyID,
		CorporateNumber:                   corporateNumber,
		AverageAge:                        info.WorkplaceInfo.BaseInfos.AverageAge,
		AverageContinuousServiceYears:     info.WorkplaceInfo.BaseInfos.AverageContinuousServiceYears,
		AverageContinuousServiceYearsType: info.WorkplaceInfo.BaseInfos.AverageContinuousServiceYearsType,
		MonthAveragePredeterminedOvertime: info.WorkplaceInfo.BaseInfos.MonthAveragePredeterminedOvertimeHours,
		FemaleWorkersProportion:           info.WorkplaceInfo.WomenActivityInfos.FemaleWorkersProportion,
		FemaleWorkersProportionType:       info.WorkplaceInfo.WomenActivityInfos.FemaleWorkersProportionType,
	}, nil
}

func (s *GBizInfoService) get(ctx context.Context, path string, out any) error {
	if s.baseURL == "" {
		return errors.New("gbizinfo: base url is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-hojinInfo-api-token", s.token)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("gbizinfo: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// flattenBusinessSummary は複数行の事業概要を1行にまとめる。
// gBizINFO は「メディア事業\nインターネット広告事業\nゲーム事業」のように
// 改行区切りで返すことがある。
func flattenBusinessSummary(summary string) string {
	fields := strings.FieldsFunc(summary, func(r rune) bool {
		return r == '\n' || r == '\r'
	})
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		if t := strings.TrimSpace(f); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "、")
}

func applyGBizProfile(company *models.Company, profile *models.GBizCompanyProfile) {
	if strings.TrimSpace(company.Name) == "" && profile.Name != "" {
		company.Name = profile.Name
	}
	// gBiz は AI より優先。空欄に加え、AI が推定で入れた値(field_sources=ai)も公式値に置き換える（SOCAIAGENT-825）。
	// 取得元不明の既存値は従来どおり上書きしない。
	// 企業が自社プロフィールで書いた項目（field_sources=company）は、空欄でも埋めない（SOCAIAGENT-957）。
	canSet := func(field string, empty bool) bool {
		src := company.FieldSources[field]
		if src == companyfetch.FieldSrcCompany {
			return false
		}
		// 求人サイト由来（job_site）も公的な値に置き換える（SOCAIAGENT-1002。出所が空の既存値は守る）
		if empty || src == companyfetch.FieldSrcAI || src == companyfetch.FieldSrcJobSite {
			if company.FieldSources == nil {
				company.FieldSources = map[string]string{}
			}
			company.FieldSources[field] = companyfetch.FieldSrcGBiz
			return true
		}
		return false
	}
	if profile.Location != "" && canSet(companyfetch.FieldLocation, strings.TrimSpace(company.Location) == "") {
		company.Location = profile.Location
	}
	if profile.EmployeeNumber > 0 && canSet(companyfetch.FieldEmployeeCount, company.EmployeeCount == 0) {
		company.EmployeeCount = profile.EmployeeNumber
		company.EmployeeCountBasis = models.EmployeeCountBasisStandalone
	}
	if len(profile.DateEstablished) >= 4 {
		if year, err := strconv.Atoi(profile.DateEstablished[:4]); err == nil && canSet(companyfetch.FieldFoundedYear, company.FoundedYear == 0) {
			company.FoundedYear = year
		}
	}
	if profile.CompanyURL != "" && canSet(companyfetch.FieldWebsiteURL, strings.TrimSpace(company.WebsiteURL) == "") {
		company.WebsiteURL = profile.CompanyURL
	}
	if strings.TrimSpace(company.CorporateNumber) == "" && profile.CorporateNumber != "" {
		company.CorporateNumber = profile.CorporateNumber
	}
	// 事業概要は企業の主要事業そのもの。ここが埋まると web_search を呼ばずに
	// 済む企業が増える(#1124)。複数行で返ることがあるので1行に均す。
	if strings.TrimSpace(profile.BusinessSummary) != "" && canSet(companyfetch.FieldMainBusiness, strings.TrimSpace(company.MainBusiness) == "") {
		company.MainBusiness = flattenBusinessSummary(profile.BusinessSummary)
	}
	if company.SourceFetchedAt == nil {
		now := time.Now()
		company.SourceFetchedAt = &now
	}
	if strings.TrimSpace(company.SourceType) == "" {
		company.SourceType = "gbizinfo"
	}
}

func (s *GBizInfoService) updateBusinessRelations(ctx context.Context, company *models.Company, procurements []models.GBizProcurement, subsidies []models.GBizSubsidy) error {
	if s.relationRepo == nil {
		return nil
	}
	for _, item := range procurements {
		// 入札・調達の相手は発注元の省庁・自治体を記載する。曖昧な共同企業体名は入れない。
		if err := s.upsertProcurementStyleRelation(
			ctx,
			company,
			item.GovernmentDepartments,
			item.Title,
			item.DateOfOrder,
			"business_procurement",
		); err != nil {
			return err
		}
	}
	for _, item := range subsidies {
		if err := s.upsertProcurementStyleRelation(
			ctx,
			company,
			item.GovernmentDepartments,
			item.Title,
			item.DateOfApproval,
			"business_subsidy",
		); err != nil {
			return err
		}
	}
	return nil
}

// upsertProcurementStyleRelation は調達・補助金の関係先として、はっきりした省庁・発注機関名のみを保存する。
func (s *GBizInfoService) upsertProcurementStyleRelation(ctx context.Context, company *models.Company, agency, title, date, relationType string) error {
	if company == nil {
		return nil
	}
	for _, name := range splitClearAgencyNames(agency) {
		if strings.EqualFold(name, company.Name) {
			continue
		}
		partnerCompany, err := s.findOrCreateProvisionalPartner(ctx, name)
		if err != nil {
			return err
		}
		if partnerCompany == nil {
			continue
		}
		parts := make([]string, 0, 2)
		if t := strings.TrimSpace(title); t != "" {
			parts = append(parts, t)
		}
		if d := strings.TrimSpace(date); d != "" {
			parts = append(parts, d)
		}
		description := strings.Join(parts, " / ")
		if err := s.relationRepo.UpsertBusinessRelation(company.ID, partnerCompany.ID, relationType, description); err != nil {
			return err
		}
	}
	return nil
}

// splitClearAgencyNames は「デジタル庁／厚労省」のような連結表記を分割し、明確な単一機関名だけ返す。
func splitClearAgencyNames(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seps := func(r rune) bool {
		switch r {
		case '/', '／', '、', ',', '，', ';', '；', '|', '｜':
			return true
		default:
			return false
		}
	}
	parts := strings.FieldsFunc(raw, seps)
	if len(parts) == 0 {
		parts = []string{raw}
	}
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, p := range parts {
		name := strings.TrimSpace(p)
		if !companyfetch.IsClearOrganizationName(name) {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, name)
	}
	return out
}

func (s *GBizInfoService) findOrCreateProvisionalPartner(ctx context.Context, name string) (*models.Company, error) {
	partnerCompany, err := s.companyRepo.FindByName(name)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}
	if partnerCompany != nil && !errors.Is(err, repository.ErrNotFound) {
		return partnerCompany, nil
	}
	now := time.Now()
	partnerCompany = &models.Company{
		IsActive:        true,
		Name:            name,
		SourceType:      "gbizinfo",
		SourceFetchedAt: &now,
		IsProvisional:   true,
		DataStatus:      "draft",
	}
	if err := s.companyRepo.Create(partnerCompany); err != nil {
		// 並列同期で同名作成が競合した場合は再取得を試みる
		existing, findErr := s.companyRepo.FindByName(name)
		if findErr == nil && existing != nil {
			return existing, nil
		}
		return nil, err
	}
	// 新規作成した関連企業自体の詳細情報(業種・住所・URL等)を埋める。
	// 失敗しても関係の保存自体はブロックしない(空データのまま残るがdraft/is_provisionalで
	// 識別でき、後から個別に再取得できるため)。
	if s.detailFetcher != nil {
		if err := s.detailFetcher.FetchAndSaveDetails(ctx, partnerCompany.ID); err != nil {
			log.Printf("[GBizInfo] 関連企業%q(id=%d)の詳細情報取得に失敗: %v", name, partnerCompany.ID, err)
		}
	}
	return partnerCompany, nil
}

func parseJointSignatures(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err == nil {
		return names
	}
	return []string{}
}

func marshalJointSignatures(names []string) string {
	cleaned := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" {
			cleaned = append(cleaned, name)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return ""
	}
	return string(b)
}

type gbizProfileResponse struct {
	HojinInfos []struct {
		CorporateNumber     string `json:"corporate_number"`
		Name                string `json:"name"`
		Kana                string `json:"kana"`
		Location            string `json:"location"`
		PostalCode          string `json:"postal_code"`
		RepresentativeName  string `json:"representative_name"`
		CapitalStock        int64  `json:"capital_stock"`
		EmployeeNumber      int    `json:"employee_number"`
		DateOfEstablishment string `json:"date_of_establishment"`
		CompanyURL          string `json:"company_url"`
		BusinessSummary     string `json:"business_summary"`
		UpdateDate          string `json:"update_date"`
	} `json:"hojin-infos"`
}

type gbizProcurementResponse struct {
	HojinInfos []struct {
		Procurement []struct {
			Amount                int64    `json:"amount"`
			DateOfOrder           string   `json:"date_of_order"`
			GovernmentDepartments string   `json:"government_departments"`
			Title                 string   `json:"title"`
			JointSignatures       []string `json:"joint_signatures"`
		} `json:"procurement"`
	} `json:"hojin-infos"`
}

type gbizSubsidyResponse struct {
	HojinInfos []struct {
		Subsidy []struct {
			Amount                string   `json:"amount"`
			DateOfApproval        string   `json:"date_of_approval"`
			GovernmentDepartments string   `json:"government_departments"`
			Note                  string   `json:"note"`
			Target                string   `json:"target"`
			Title                 string   `json:"title"`
			JointSignatures       []string `json:"joint_signatures"`
		} `json:"subsidy"`
	} `json:"hojin-infos"`
}

type gbizFinanceResponse struct {
	HojinInfos []struct {
		Finance struct {
			AccountingStandards string `json:"accounting_standards"`
			FiscalYearCoverPage string `json:"fiscal_year_cover_page"`
			ManagementIndex     []struct {
				Period        string `json:"period"`
				NetSales      int64  `json:"net_sales_summary_of_business_results"`
				NetIncomeLoss int64  `json:"net_income_loss_summary_of_business_results"`
				TotalAssets   int64  `json:"total_assets_summary_of_business_results"`
				NetAssets     int64  `json:"net_assets_summary_of_business_results"`
			} `json:"management_index"`
		} `json:"finance"`
	} `json:"hojin-infos"`
}

type gbizWorkplaceResponse struct {
	HojinInfos []struct {
		WorkplaceInfo struct {
			BaseInfos struct {
				AverageAge                             float64 `json:"average_age"`
				AverageContinuousServiceYears          float64 `json:"average_continuous_service_years"`
				AverageContinuousServiceYearsType      string  `json:"average_continuous_service_years_type"`
				MonthAveragePredeterminedOvertimeHours float64 `json:"month_average_predetermined_overtime_hours"`
			} `json:"base_infos"`
			WomenActivityInfos struct {
				FemaleWorkersProportion     float64 `json:"female_workers_proportion"`
				FemaleWorkersProportionType string  `json:"female_workers_proportion_type"`
			} `json:"women_activity_infos"`
		} `json:"workplace_info"`
	} `json:"hojin-infos"`
}
