package company

import (
	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/gbizinfo"
	"Backend/internal/services/houjinbangou"
	"Backend/internal/services/prompts"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// CompanyInfoResult は企業基本情報の取得結果。
type CompanyInfoResult struct {
	Description        string `json:"description"`
	Industry           string `json:"industry"`
	Location           string `json:"location"`
	CorporateNumber    string `json:"corporate_number,omitempty"`
	WebsiteURL         string `json:"website_url"`
	FoundedYear        int    `json:"founded_year"`
	EmployeeCount      int    `json:"employee_count"`
	EmployeeCountBasis string `json:"employee_count_basis,omitempty"` // consolidated|standalone
	MainBusiness       string `json:"main_business"`
	Culture            string `json:"culture"`
	WorkStyle          string `json:"work_style"`
	TechStack          string `json:"tech_stack,omitempty"`
	WelfareDetails     string `json:"welfare_details,omitempty"`
	Source             string `json:"source,omitempty"`
	SourceURL          string `json:"source_url,omitempty"`
	ModelUsed          string `json:"model_used,omitempty"`
	Confidence         string `json:"confidence,omitempty"`
	PromptVersion      string `json:"prompt_version,omitempty"`
	// Phase 3 運用メタ: TTL / 予算ガードで Search をスキップしたとき
	FromCache      bool   `json:"from_cache,omitempty"`
	BudgetExceeded bool   `json:"budget_exceeded,omitempty"`
	SkipReason     string `json:"skip_reason,omitempty"` // ttl | budget
	// FieldSources はフィールド→取得元（companies.field_sources）。ai は推定。表は companyfetch.fieldSourcePolicy。
	FieldSources map[string]string `json:"field_sources,omitempty"`
}

// CompanyInfoFetcher は gBizINFO を足がかりにしつつ、不足分は AI（安価 Search→Parse）で充足する。
// 高額な deep search は使わない。非上場など gBiz で足りない企業を AI 取得で補う。
type CompanyInfoFetcher struct {
	repo   repository.CompanyRepository
	llm    *companyfetch.LLM
	gbiz   *gbizinfo.GBizInfoService
	flight *CompanySearchFlight
	shared *SearchContext
	houjin HoujinAddressFinder

	// provisionFailures は ProvisionByName が失敗した企業名の記録（#1124）。
	// 打ち間違えを繰り返し投げられたときに毎回 Web検索を払わないためのネガティブキャッシュ。
	provisionMu       sync.RWMutex
	provisionFailures map[string]time.Time
}

// HoujinAddressFinder は法人番号から登記上の所在地を引く国税庁 API（houjinbangou.Client）。
type HoujinAddressFinder interface {
	Enabled() bool
	FindByNumber(ctx context.Context, corporateNumber string) (*houjinbangou.Corporation, error)
	ResolveCorporateNumber(ctx context.Context, name, locationHint string) (*houjinbangou.Corporation, error)
}

// SetHoujinAddressFinder は gBiz に所在地が無い企業を法人番号 API で補うクライアントを注入する（SOCAIAGENT-825）。
func (f *CompanyInfoFetcher) SetHoujinAddressFinder(h HoujinAddressFinder) { f.houjin = h }

func NewCompanyInfoFetcher(repo repository.CompanyRepository, client *openai.Client, gbiz ...*gbizinfo.GBizInfoService) *CompanyInfoFetcher {
	f := &CompanyInfoFetcher{repo: repo, llm: companyfetch.NewLLM(client)}
	if len(gbiz) > 0 {
		f.gbiz = gbiz[0]
	}
	return f
}

// SetSearchBudget は月次 Search 予算ガードを注入する。
// SetSharedSearch は企業ごとに1回だけ行う検索の結果を共有する入れ物を注入する。
// 未注入なら従来どおり系統ごとに検索する(#1124)。
func (f *CompanyInfoFetcher) SetSharedSearch(sc *SearchContext) {
	if f != nil {
		f.shared = sc
	}
}

func (f *CompanyInfoFetcher) SetSearchBudget(budget companyfetch.SearchBudget) {
	if f == nil {
		return
	}
	if f.llm == nil {
		f.llm = &companyfetch.LLM{}
	}
	f.llm.Budget = budget
}

// SetSearchFlight は企業キー単位の singleflight を注入する。
func (f *CompanyInfoFetcher) SetSearchFlight(flight *CompanySearchFlight) {
	if f != nil {
		f.flight = flight
	}
}

const companyInfoJSONSchema = `{
  "description": "企業概要（100〜200文字程度）",
  "industry": "業種（例: IT・ソフトウェア, 金融, 製造業）",
  "location": "本社所在地（例: 東京都渋谷区）",
  "website_url": "公式サイトURL（https://から始まる）",
  "founded_year": 設立年（整数、不明なら0）,
  "employee_count": 従業員数（整数。検索結果に根拠があるときだけ。不明なら0）,
  "employee_count_basis": "consolidated（連結）または standalone（単体）。根拠から区別できないときは空文字",
  "main_business": "主要事業内容（50〜100文字程度）",
  "culture": "企業文化・働き方の特徴（50〜100文字程度）",
  "work_style": "勤務スタイル（リモート / ハイブリッド / オフィス のいずれか、不明なら空文字）",
  "tech_stack": "主要技術スタック（カンマ区切り。不明なら空文字）",
  "welfare_details": "福利厚生の要点（不明なら空文字）"
}`

// FetchAndSave は指定企業の基本情報を返す。
// forceRefresh=false かつ InfoFetchedAt が TTL 内なら AI を呼ばずに既存データを返す。
func (f *CompanyInfoFetcher) FetchAndSave(ctx context.Context, companyID uint, forceRefresh bool) (*CompanyInfoResult, error) {
	company, err := f.repo.FindByID(companyID)
	if err != nil {
		return nil, fmt.Errorf("company not found: %w", err)
	}

	// TTL 内でも概要+公式URLが揃っていなければ再取得する（スタンプだけ進んだ残骸・FE不足表示との整合）。
	// 技術取得と同様。強制更新は force。
	if !forceRefresh && companyfetch.IsFresh(company.InfoFetchedAt, companyfetch.TTLInfo) &&
		companyfetch.HasBasicInfo(company.Description, company.WebsiteURL) {
		return markInfoCacheSkip(companyInfoFromModel(company), "ttl", false), nil
	}

	run := func() (any, error) {
		return f.acquireForCompany(ctx, company)
	}
	var result *CompanyInfoResult
	if f.flight != nil {
		v, ferr := f.flight.Do("info", infoFlightKey(company), run)
		err = ferr
		if v != nil {
			result, _ = v.(*CompanyInfoResult)
		}
	} else {
		result, err = f.acquireForCompany(ctx, company)
	}
	if err != nil {
		if errors.Is(err, companyfetch.ErrSearchBudgetExceeded) {
			// 超過時はキャッシュ（既存DB）のみで継続
			return markInfoCacheSkip(companyInfoFromModel(company), "budget", true), nil
		}
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("company info acquire returned nil")
	}

	before := *company
	before.FieldSources = maps.Clone(company.FieldSources)
	applyCompanyInfoResult(company, result)
	// 登記で分かった法人番号は、差分保存と同じ UPDATE で、番号が空の行にだけ書く（SaveFetchedInfo）。
	// 行全体の保存（Update=Save）にすると、取得中に企業が保存した所在地を古い値で戻してしまう。
	if strings.TrimSpace(company.CorporateNumber) == "" && result.CorporateNumber != "" {
		company.CorporateNumber = result.CorporateNumber
	}
	now := time.Now()
	company.SourceType = result.Source
	// Search フォールバック時も SourceURL を明示更新し、旧スクレイプ URL の残存を防ぐ
	company.SourceURL = result.SourceURL
	company.SourceFetchedAt = &now
	// 更新後の company（今回の取得結果＋既存の URL/所在地など）で判定する。
	// 手がかりがあれば疎データでもスタンプする（取得試行の記録）。
	// ただし再取得スキップは HasBasicInfo（概要+公式URL）揃い時のみ（FetchAndSave 先頭参照）。
	if companyfetch.HasBasicInfoFootprint(company.Description, company.WebsiteURL, company.Location) {
		company.InfoFetchedAt = &now
	}
	company.LastModelUsed = result.ModelUsed
	company.LastFetchConfidence = result.Confidence

	// 行全体ではなく、変わった項目と取得の記録だけを書く。取得の最中に企業が自社プロフィールを保存しても、
	// 企業の値（取得元 company）は書く時点で守られる（SOCAIAGENT-957）。
	if err := f.repo.SaveFetchedInfo(ctx, company, changedInfoFields(&before, company)); err != nil {
		return nil, fmt.Errorf("failed to update company: %w", err)
	}
	return result, nil
}

// changedInfoFields は取得で値か取得元が変わった項目（field_sources のキー）を返す。
func changedInfoFields(before, after *models.Company) []string {
	var fields []string
	for field, changed := range map[string]bool{
		companyfetch.FieldDescription:    before.Description != after.Description,
		companyfetch.FieldIndustry:       before.Industry != after.Industry,
		companyfetch.FieldLocation:       before.Location != after.Location,
		companyfetch.FieldWebsiteURL:     before.WebsiteURL != after.WebsiteURL,
		companyfetch.FieldFoundedYear:    before.FoundedYear != after.FoundedYear,
		companyfetch.FieldEmployeeCount:  before.EmployeeCount != after.EmployeeCount || before.EmployeeCountBasis != after.EmployeeCountBasis,
		companyfetch.FieldMainBusiness:   before.MainBusiness != after.MainBusiness,
		companyfetch.FieldCulture:        before.Culture != after.Culture,
		companyfetch.FieldWorkStyle:      before.WorkStyle != after.WorkStyle,
		companyfetch.FieldTechStack:      before.TechStack != after.TechStack,
		companyfetch.FieldWelfareDetails: before.WelfareDetails != after.WelfareDetails,
	} {
		if changed || before.FieldSources[field] != after.FieldSources[field] {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)
	return fields
}

// FetchAndSaveDetails は FetchAndSave の結果を捨てるアダプタ。
// gbizinfo.CompanyDetailFetcher インターフェースを満たすために用意している
// (gbizinfoパッケージはcompanyパッケージをimportできないため、company側から
// このシグネチャで注入する)。
func (f *CompanyInfoFetcher) FetchAndSaveDetails(ctx context.Context, companyID uint) error {
	_, err := f.FetchAndSave(ctx, companyID, false)
	return err
}

// ErrInvalidPromptVersion は確定保存で受け取った版ラベルの形式が不正なことを表す。
var ErrInvalidPromptVersion = errors.New("invalid prompt_version")

// ConfirmAndSave はプレビュー済みの構造化結果を LLM 再実行なしで DB に確定保存する。
// info_fetched_at / last_model_used / last_fetch_confidence も同時更新する。
func (f *CompanyInfoFetcher) ConfirmAndSave(companyID uint, result *CompanyInfoResult) (*CompanyInfoResult, error) {
	if result == nil {
		return nil, fmt.Errorf("result is required")
	}
	// 版はクライアントから届く値なので信頼しない。varchar(64) を超えると保存全体が失敗する。
	if result.PromptVersion != "" && !prompts.ValidPromptVersion(result.PromptVersion) {
		return nil, ErrInvalidPromptVersion
	}
	company, err := f.repo.FindByID(companyID)
	if err != nil {
		return nil, fmt.Errorf("company not found: %w", err)
	}

	// 出所の記録はクライアントから届く値なので信じない。出所を gbizinfo と偽って別のURLを公的な値に見せられないように、
	// 確定した値は管理画面の手入力と同じく出所なしで書く（値を変えた項目は元の出所を消す。SOCAIAGENT-1002）
	result.FieldSources = nil
	prevURL := company.WebsiteURL
	applyCompanyInfoResult(company, result)
	if company.WebsiteURL != prevURL {
		// 職員も確定できるので、出所を消さずに IR の取り込みが読まない出所にする（消すと審査済みの会社では読まれる）
		if company.FieldSources == nil {
			company.FieldSources = map[string]string{}
		}
		company.FieldSources[companyfetch.FieldWebsiteURL] = companyfetch.FieldSrcManualConfirm
	}
	now := time.Now()
	if result.Source != "" {
		company.SourceType = result.Source
	}
	if result.SourceURL != "" {
		company.SourceURL = result.SourceURL
	}
	company.SourceFetchedAt = &now
	if companyfetch.HasBasicInfoFootprint(company.Description, company.WebsiteURL, company.Location) {
		company.InfoFetchedAt = &now
	}
	if result.ModelUsed != "" {
		company.LastModelUsed = result.ModelUsed
	}
	if result.Confidence != "" {
		company.LastFetchConfidence = result.Confidence
	}

	if err := f.repo.Update(company); err != nil {
		return nil, fmt.Errorf("failed to update company: %w", err)
	}
	return companyInfoFromModel(company), nil
}

// ProvisionByName は DB に無い企業を取得して登録する（#1124）。
//
// 従来、履歴書レビューで未登録の企業名が来ると Web検索で実在確認だけを行い、
// **結果を捨てていた**。1コールあたり約3万入力トークン払って真偽値しか得られず、
// 企業情報が無いのでレビューは一般論になり、次に同じ企業名が来ればまた払っていた。
//
// ここでは同じ取得結果を companies に登録する。以後その企業は
// 履歴書レビュー・企業検索・マッチング・面接ヒントのすべてから
// 追加コストなしで参照できる（既存企業と同じ扱いになる）。
//
// 取得は gBizinfo（無料）を先に試すが、**AI 検索は事実上必ず走る**。
// gBizinfo は法人登記由来のため文化・働き方・主要事業を返さず、
// enrichGapsWithAI の穴判定(companyInfoHasGaps)がそれらの空欄で必ず真になるため。
// なお gBiz と AI Search の間で公式サイト本文の取得も走る(enrichGapsWithAI 参照)。
// 「gBiz で済めば無料」ではなく「gBiz は AI の入力を良くするだけ」と考えること。
//
// 検索予算（SearchBudget）は SearchLiteJSON の入口で効く
// （main.go で SetSearchBudget 済み。未注入なら何も止まらない）。
//
// 十分な情報が得られなければ登録せずエラーを返す（推測で企業を作らない）。
func (f *CompanyInfoFetcher) ProvisionByName(ctx context.Context, companyName string) (*models.Company, error) {
	name := strings.TrimSpace(companyName)
	if name == "" {
		return nil, fmt.Errorf("company name is empty")
	}

	key := normalizeCompanyKey(name)
	// 直近で取得に失敗した名前は再試行しない（#1124）。
	// 打ち間違えを繰り返し投げられたときに毎回 Web検索を払わないため。
	if f.recentlyFailedProvision(key) {
		return nil, fmt.Errorf("企業情報を取得できませんでした（直近の試行が失敗）: %s", name)
	}

	// 同名の同時リクエストで二重登録しないよう singleflight を通す
	run := func() (any, error) {
		// 直前に別リクエストが登録している可能性があるので再確認する
		if existing, err := f.repo.FindByName(name); err == nil && existing != nil {
			return existing, nil
		}

		result, err := f.Acquire(ctx, name, "")
		if err != nil {
			// 取得エラーは記録しない。
			//
			// タイムアウト・ユーザー離脱・OpenAI の 5xx・空応答・JSONデコード失敗は
			// いずれも「その企業が存在しない」証拠ではなく、こちら側やプロバイダの都合。
			// 記録すると実在する企業が1時間ブロックされ、しかも DB に無いので
			// 企業検索からも選べず行き止まりになる。
			//
			// 代償として、検索が走った後で失敗するケース（JSONデコード失敗など）は
			// 再送のたびに課金される。予算超過は ErrSearchBudgetExceeded が
			// 検索の手前で返るので課金されず、ここでは問題にならない。
			// 行き止まりを作るより、その分を払うほうがましと判断している。
			return nil, err
		}
		if result == nil || !companyInfoIsSubstantive(result) {
			// 取得は成功したのに中身が無い = 打ち間違いなど「実在しない企業名」の signal。
			// ネガティブキャッシュはこの場合だけ効かせる。
			f.markProvisionFailed(key)
			return nil, fmt.Errorf("企業情報を取得できませんでした: %s", name)
		}

		now := time.Now()
		company := &models.Company{
			Name:            name,
			SourceType:      result.Source,
			SourceURL:       result.SourceURL,
			SourceFetchedAt: &now,
			InfoFetchedAt:   &now,
			// 取得直後は暫定。人手または後続の取得で確定させる
			IsProvisional:       true,
			DataStatus:          "draft",
			IsActive:            true,
			LastModelUsed:       result.ModelUsed,
			LastFetchConfidence: result.Confidence,
		}
		applyCompanyInfoResult(company, result)
		if strings.TrimSpace(company.CorporateNumber) == "" {
			company.CorporateNumber = strings.TrimSpace(result.CorporateNumber)
		}
		if strings.TrimSpace(company.Name) == "" {
			company.Name = name
		}
		if err := f.repo.Create(company); err != nil {
			return nil, fmt.Errorf("failed to create company: %w", err)
		}
		return company, nil
	}

	var v any
	var err error
	if f.flight != nil {
		v, err = f.flight.Do("provision", key, run)
	} else {
		v, err = run()
	}
	if err != nil {
		return nil, err
	}
	company, _ := v.(*models.Company)
	if company == nil {
		return nil, fmt.Errorf("company provision returned nil: %s", name)
	}
	return company, nil
}

// companyInfoIsSubstantive は登録に足る中身があるかを判定する。
//
// 事業内容（Description か MainBusiness）を必須にする。業種や公式URLだけでは
// 「打ち間違えた名前 ＋ 情報通信業」のレコードが学生の企業検索に載ってしまう。
// 企業briefの中核も事業内容なので、これが無い企業を登録しても
// レビューは一般論になり、登録する意味がない。
func companyInfoIsSubstantive(result *CompanyInfoResult) bool {
	return strings.TrimSpace(result.Description) != "" ||
		strings.TrimSpace(result.MainBusiness) != ""
}

// provisionFailureTTL は取得に失敗した企業名を再試行しない期間（#1124）。
//
// これが無いと、打ち間違えた企業名を投げるたびに gBizinfo + Web検索（最大3回）が
// フルで走る。singleflight は同時実行しかまとめないので、間隔を空けた再送は素通りする。
const provisionFailureTTL = time.Hour

// markProvisionFailed / recentlyFailedProvision は失敗した企業名を一定時間おぼえる。
func (f *CompanyInfoFetcher) markProvisionFailed(key string) {
	f.provisionMu.Lock()
	defer f.provisionMu.Unlock()
	if f.provisionFailures == nil {
		f.provisionFailures = map[string]time.Time{}
	}
	// 有効期限切れをここで掃除する。件数が増え続けないようにするだけなので
	// ponytail: 専用の purge ループは置かない
	now := time.Now()
	for k, at := range f.provisionFailures {
		if now.Sub(at) > provisionFailureTTL {
			delete(f.provisionFailures, k)
		}
	}
	f.provisionFailures[key] = now
}

func (f *CompanyInfoFetcher) recentlyFailedProvision(key string) bool {
	f.provisionMu.RLock()
	defer f.provisionMu.RUnlock()
	at, ok := f.provisionFailures[key]
	return ok && time.Since(at) <= provisionFailureTTL
}

// Acquire は企業名から基本情報をプレビュー取得する（DB 非更新）。
func (f *CompanyInfoFetcher) Acquire(ctx context.Context, companyName, websiteURL string) (*CompanyInfoResult, error) {
	// 企業名だけのプレビューは企業 ID が無いので、A/B の対象にしない（#1976）。
	ctx = f.withCompanyExtractionVersion(ctx, 0)
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	var result *CompanyInfoResult
	var err error
	if f.gbiz != nil {
		if gbizResult, gbizErr := f.acquireFromGBizName(ctx, companyName); gbizErr == nil && gbizResultUseful(gbizResult) {
			result, err = f.enrichGapsWithAI(ctx, 0, companyName, websiteURL, gbizResult)
		}
	}
	if result == nil && err == nil {
		result, err = aiOnlyResult(f.acquireViaAISearch(ctx, companyName, websiteURL))
	}
	if err != nil {
		return result, err
	}
	f.applyRegistryLocation(ctx, companyName, "", "", "", result)
	return result, nil
}

func (f *CompanyInfoFetcher) acquireForCompany(ctx context.Context, company *models.Company) (*CompanyInfoResult, error) {
	result, err := f.acquireForCompanyBase(ctx, company)
	if err != nil {
		return result, err
	}
	source := ""
	if company.FieldSources != nil {
		source = company.FieldSources[companyfetch.FieldLocation]
	}
	// 法人番号の保存は FetchAndSave の差分保存でまとめて行う（ここでは書かない）。
	f.applyRegistryLocation(ctx, company.Name, company.CorporateNumber, company.Location, source, result)
	return result, nil
}

// fillLocationFromHoujin は法人番号が分かっている企業の所在地を、国税庁 API の登記で置き換える。
// 企業が自社プロフィールで書いた所在地は置き換えない。APP_ID 未設定・取得失敗・閉鎖法人は何もしない。
func (f *CompanyInfoFetcher) fillLocationFromHoujin(ctx context.Context, company *models.Company, result *CompanyInfoResult) {
	source := ""
	if company != nil && company.FieldSources != nil {
		source = company.FieldSources[companyfetch.FieldLocation]
	}
	number := ""
	name := ""
	if company != nil {
		number = company.CorporateNumber
		name = company.Name
	}
	location := ""
	if company != nil {
		location = company.Location
	}
	f.applyRegistryLocation(ctx, name, number, location, source, result)
}

// applyRegistryLocation は商号か法人番号で登記を引き、所在地をその住所にする。
// 法人番号が無いときの名前検索には既存の所在地（locationHint）を渡し、日次の法人番号補完・gBiz の番号解決と
// 同じ所在地の照合を通す。照合で拒否される候補の番号と住所は採らない（取得側が番号の新しい書き込み元になるため）。
func (f *CompanyInfoFetcher) applyRegistryLocation(ctx context.Context, companyName, corporateNumber, locationHint, locationSource string, result *CompanyInfoResult) {
	if result == nil || locationSource == companyfetch.FieldSrcCompany || f.houjin == nil || !f.houjin.Enabled() {
		return
	}
	number := strings.TrimSpace(result.CorporateNumber)
	if number == "" {
		number = strings.TrimSpace(corporateNumber)
	}
	var corp *houjinbangou.Corporation
	var err error
	if number == "" {
		corp, err = f.houjin.ResolveCorporateNumber(ctx, companyName, locationHint)
	} else {
		corp, err = f.houjin.FindByNumber(ctx, number)
	}
	if err != nil {
		log.Printf("houjinbangou location lookup failed name=%s: %v", companyName, err)
		return
	}
	if corp == nil || corp.IsClosed() || corp.Address() == "" {
		return
	}
	result.CorporateNumber = corp.CorporateNumber
	if result.CorporateNumber == "" {
		result.CorporateNumber = number
	}
	result.Location = corp.Address()
	result.setFieldSource(companyfetch.FieldLocation, companyfetch.FieldSrcHoujin)
}

func (f *CompanyInfoFetcher) acquireForCompanyBase(ctx context.Context, company *models.Company) (*CompanyInfoResult, error) {
	ctx = f.withCompanyExtractionVersion(ctx, company.ID)
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	if f.gbiz != nil {
		if result, err := f.acquireFromGBizCompany(ctx, company); err == nil && gbizResultUseful(result) {
			return f.enrichGapsWithAI(ctx, company.ID, company.Name, company.WebsiteURL, result)
		}
	}

	return aiOnlyResult(f.acquireViaAISearch(ctx, company.Name, company.WebsiteURL))
}

// aiOnlyResult は AI 検索だけで得た結果の取得元を ai と記録する（SOCAIAGENT-825）。
// 取得元が無いと保存時の表の判定を素通りし、gBiz 由来の値を AI で置き換えてしまう。
// 所在地は AI では入れない項目なので捨てる（空なら法人番号 API で埋められる）。
func aiOnlyResult(r *CompanyInfoResult, err error) (*CompanyInfoResult, error) {
	if err != nil || r == nil {
		return r, err
	}
	if !companyfetch.FieldSourceAllowed(companyfetch.FieldLocation, companyfetch.FieldSrcAI) {
		r.Location = ""
	}
	r.markFieldSources(companyfetch.FieldSrcAI)
	return r, nil
}

// withCompanyExtractionVersion は企業情報の抽出の版を決める。利用者を持たない経路なので、
// A/B は企業を単位に割り当てる（#1976）。context の実行主体（操作した管理者）は使わない。
// companyID が 0 なら A/B の対象にしない。
func (f *CompanyInfoFetcher) withCompanyExtractionVersion(ctx context.Context, companyID uint) context.Context {
	ctx, _ = prompts.WithPromptVersionFor(ctx, prompts.StageCompanyExtraction, prompts.CompanySubject(companyID))
	return ctx
}

func (f *CompanyInfoFetcher) acquireFromGBizCompany(ctx context.Context, company *models.Company) (*CompanyInfoResult, error) {
	if strings.TrimSpace(company.CorporateNumber) == "" {
		hits, err := f.gbiz.SearchByName(ctx, company.Name)
		if err != nil || len(hits) == 0 {
			return nil, fmt.Errorf("gbizinfo: corporate number not found for %s", company.Name)
		}
		hit := pickGBizHit(hits, company.Name, company.Location)
		if hit == nil {
			return nil, fmt.Errorf("gbizinfo: 商号が一致する法人を特定できませんでした: %s", company.Name)
		}
		company.CorporateNumber = hit.CorporateNumber
		if company.WebsiteURL == "" && hit.CompanyURL != "" {
			company.WebsiteURL = hit.CompanyURL
		}
		if company.Location == "" && hit.Location != "" {
			company.Location = hit.Location
		}
		if company.EmployeeCount == 0 && hit.EmployeeNumber > 0 {
			company.EmployeeCount = hit.EmployeeNumber
			company.EmployeeCountBasis = models.EmployeeCountBasisStandalone
		}
		// 名前検索で見つけた法人番号などの保存。失敗しても続ける。SyncCompany は DB から読み直すので、
		// 保存できていなければ国税庁 API で法人番号を引き直す（引けなければ AI 検索に回る）。
		// ここでエラーを返すと、引き直せる場合でも AI 検索に回り、費用が増える。
		// AI で取得した結果の保存（FetchAndSave など）は、もともとエラーを返している（#2002）
		if err := f.repo.Update(company); err != nil {
			log.Printf("gbizinfo search hit save failed company_id=%d: %v (continuing; sync will look it up again)", company.ID, err)
		}
	}

	if _, err := f.gbiz.SyncCompany(ctx, company.ID); err != nil {
		return nil, err
	}
	updated, err := f.repo.FindByID(company.ID)
	if err != nil {
		return nil, err
	}
	*company = *updated

	result := companyInfoFromModel(company)
	result.Source = companyfetch.SourceGBiz
	result.Confidence = companyfetch.ConfidenceHigh
	result.ModelUsed = "gbizinfo"
	return result, nil
}

func (f *CompanyInfoFetcher) acquireFromGBizName(ctx context.Context, companyName string) (*CompanyInfoResult, error) {
	hits, err := f.gbiz.SearchByName(ctx, companyName)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, fmt.Errorf("gbizinfo: no match for %s", companyName)
	}
	hit := pickGBizHit(hits, companyName, "")
	if hit == nil {
		return nil, fmt.Errorf("gbizinfo: 商号が一致する法人を特定できませんでした: %s", companyName)
	}
	basis := ""
	if hit.EmployeeNumber > 0 {
		basis = models.EmployeeCountBasisStandalone
	}
	result := &CompanyInfoResult{
		CorporateNumber:    hit.CorporateNumber,
		Location:           hit.Location,
		WebsiteURL:         hit.CompanyURL,
		EmployeeCount:      hit.EmployeeNumber,
		EmployeeCountBasis: basis,
		Source:             companyfetch.SourceGBiz,
		Confidence:         companyfetch.ConfidenceHigh,
		ModelUsed:          "gbizinfo",
	}
	result.markFieldSources(companyfetch.FieldSrcGBiz)
	return result, nil
}

func gbizResultUseful(r *CompanyInfoResult) bool {
	if r == nil {
		return false
	}
	return r.CorporateNumber != "" || r.Location != "" || r.WebsiteURL != "" || r.EmployeeCount > 0 || r.FoundedYear > 0 || r.Description != ""
}

// enrichGapsWithAI は gBiz で埋まった結果の空欄だけ、安価 AI Search で補完する。
func (f *CompanyInfoFetcher) enrichGapsWithAI(ctx context.Context, companyID uint, companyName, websiteURL string, base *CompanyInfoResult) (*CompanyInfoResult, error) {
	if !companyInfoHasGaps(base) {
		return base, nil
	}
	siteURL := firstNonEmpty(websiteURL, base.WebsiteURL)

	// 公式サイトの本文から穴を埋める経路。既定では無効。
	//
	// 相手サイトの利用規約が自動取得を禁じている場合があり、規約は企業ごとに
	// 異なるため機械的に判断できない。法務確認(SOCAIAGENT-327)が済むまでは
	// 動かさない。COMPANY_WEBSITE_EXTRACT=1 と連絡先 COMPANY_BOT_CONTACT の
	// 両方があるときだけ走る。robots.txt は collectWebsiteText が確認する。
	//
	// #1338 の時点では gBizINFO が 404 で必ず失敗していたため、この経路には
	// そもそも到達していなかった。#1341 で gBizINFO を直した結果、意図せず
	// 動き出す状態になっていた。
	//
	// 有効化してもコスト削減にはならない。実測では「勤務スタイル」が公式サイトから
	// ほぼ取れず、下の穴判定に含まれているため、多くの場合そのまま Search へ進む。
	// Search を省けるのは gBiz とサイトを合わせて companyInfoHasGaps の6項目が
	// 埋まったときだけで、それ以外は公式サイトの HTTP 取得(最大3ページ + politeDelay)と
	// 安価モデルの抽出コールを払ったうえで Search も呼ぶ純増になる。
	// #1124 でコストを触るときはここを見ること。
	if websiteExtractEnabled() {
		if site, siteErr := f.acquireFromWebsite(ctx, companyName, siteURL); siteErr == nil {
			mergeCompanyInfoFrom(base, site, companyfetch.FieldSrcSite)
			if !companyInfoHasGaps(base) {
				base.Source = companyfetch.SourceGBiz + "+" + companyfetch.SourceScrape
				base.Confidence = companyfetch.ConfidenceMedium
				if site.ModelUsed != "" {
					base.ModelUsed = "gbizinfo+" + site.ModelUsed
				}
				return base, nil
			}
		} else {
			// JS描画のサイトなど、本文が取れないことは珍しくない。Searchへ戻すだけ。
			log.Printf("website extract skipped company=%s: %v", companyName, siteErr)
		}
	}

	ai, err := f.acquireViaAISearch(ctx, companyName, siteURL)
	if err != nil {
		// Search モデル廃止などで AI が落ちても、gBiz の法人データは返す。
		// ここで error にするとバッチが「失敗 N」になり、保存済み gBiz も無かったことになる。
		log.Printf("ai gap enrich failed company=%s: %v (keeping gbiz)", companyName, err)
		if base.ModelUsed == "" {
			base.ModelUsed = "gbizinfo"
		}
		base.ModelUsed += "+ai_enrich_failed"
		return base, nil
	}
	logConflicts(companyID, DetectConflicts(base, ai))
	mergeCompanyInfoGaps(base, ai)
	if ai.ModelUsed != "" {
		base.ModelUsed = "gbizinfo+" + ai.ModelUsed
	}
	base.Source = companyfetch.SourceGBiz + "+" + companyfetch.SourceWebSearch
	base.Confidence = companyfetch.ConfidenceMedium
	return base, nil
}

// websiteExtractEnabled は公式サイトからの本文取得を行うかを返す。
//
// 既定は無効。利用規約の扱いを詰めるまで自動では動かさない。
// 連絡先の無いボットで相手サイトを読まないよう、COMPANY_BOT_CONTACT も必須にする。
func websiteExtractEnabled() bool {
	return os.Getenv("COMPANY_WEBSITE_EXTRACT") == "1" && companyfetch.BotContact() != ""
}

// companyInfoHasGaps は AI で補う必要のある空欄が残っているかを返す。
//
// 社風(Culture)・働き方(WorkStyle)は見ない（SOCAIAGENT-723）。gBizINFO では埋まらないため、
// これを条件に入れると gBiz で基本情報がそろっても毎回 Web検索が走っていた。
// 空のままなら「未確認」として扱い、推測で埋めない。
func companyInfoHasGaps(r *CompanyInfoResult) bool {
	return r.Description == "" || r.MainBusiness == "" || r.Industry == "" || r.WebsiteURL == ""
}

// acquireFromWebsite は公式サイトの本文から情報を組み立てる（web_search を使わない）。
//
// 本文が取れなければエラーを返す。呼び出し側は web_search へ戻すこと。
func (f *CompanyInfoFetcher) acquireFromWebsite(ctx context.Context, companyName, websiteURL string) (*CompanyInfoResult, error) {
	if strings.TrimSpace(websiteURL) == "" {
		return nil, fmt.Errorf("公式サイトURLが無いためスキップします")
	}

	text, err := collectWebsiteText(ctx, websiteURL)
	if err != nil {
		return nil, err
	}

	result, err := f.acquireCheapExtract(ctx, companyName, websiteURL, text)
	if err != nil {
		return nil, err
	}
	// 読んだページが根拠なので、検索結果ではなくスクレイプとして記録する。
	result.Source = companyfetch.SourceScrape
	result.SourceURL = strings.TrimSpace(websiteURL)
	if result.WebsiteURL == "" {
		result.WebsiteURL = strings.TrimSpace(websiteURL)
	}
	result.PromptVersion = promptVersionFromContext(ctx)
	return result, nil
}

// acquireViaAISearch は安価な mini-search → Parse で事実のみ取得する（deep search なし）。
func (f *CompanyInfoFetcher) acquireViaAISearch(ctx context.Context, companyName, websiteURL string) (*CompanyInfoResult, error) {
	if f.llm == nil || f.llm.Client == nil {
		return nil, fmt.Errorf("openai client is nil")
	}

	systemPrompt := prompts.Body(prompts.StageCompanyExtraction, promptVersionFromContext(ctx), prompts.BodyCompanyExtractSearch, companyExtractSearchSystemPrompt)
	searchPrompt, parseUser := buildCompanyInfoSearchPrompts(companyName, websiteURL)
	// 検索は企業ごとに1回に寄せる。relations / tech も同じ結果を使うため、
	// web_search の固定課金(8,000トークン/call)が1社1回で済む(#1124)。
	// 共有が未注入なら従来どおり検索+解析をまとめて行う。
	var raw, modelsUsed string
	var err error
	if f.shared != nil {
		searchText, searchModel, searchErr := f.shared.Fetch(companyName, func() (string, string, error) {
			return f.llm.SearchLiteJSON(ctx, sharedSearchPrompt(companyName, websiteURL), 1500)
		})
		if searchErr != nil {
			return nil, fmt.Errorf("企業情報のAI取得失敗: %w", searchErr)
		}
		parsed, parseModel, parseErr := f.llm.ParseJSONWithSchema(ctx, systemPrompt,
			parseUser+"\n\n---\n検索結果:\n"+companyfetch.TrimText(searchText, 2000), 600,
			companyInfoResponseSchema())
		if parseErr != nil {
			return nil, fmt.Errorf("企業情報のAI取得失敗: %w", parseErr)
		}
		raw, modelsUsed = parsed, searchModel+"+"+parseModel
	} else {
		raw, modelsUsed, err = f.llm.SearchLiteThenParseWithSchema(ctx, searchPrompt, systemPrompt, parseUser, 600, companyInfoResponseSchema())
		if err != nil {
			return nil, fmt.Errorf("企業情報のAI取得失敗: %w", err)
		}
	}
	result, err := parseCompanyInfoResult(raw)
	if err != nil {
		return nil, err
	}
	result.Source = companyfetch.SourceWebSearch
	result.SourceURL = strings.TrimSpace(websiteURL)
	result.ModelUsed = modelsUsed
	result.Confidence = companyfetch.ConfidenceMedium
	result.PromptVersion = promptVersionFromContext(ctx)
	return result, nil
}

// mergeCompanyInfoGaps は AI(web_search)の結果で base の空欄だけを埋める。
func mergeCompanyInfoGaps(base, ai *CompanyInfoResult) {
	mergeCompanyInfoFrom(base, ai, companyfetch.FieldSrcAI)
}

// mergeCompanyInfoFrom は src を取得元として base の空欄だけを埋め、埋めた項目を FieldSources に記録する。
// 既に値がある項目は上書きしない（公式値を落とさない）。フィールドごとに src が許可されているかは
// companyfetch の表で決まり、所在地など AI 不可の項目は空でも入れない（SOCAIAGENT-825）。
func mergeCompanyInfoFrom(base, in *CompanyInfoResult, src string) {
	if in.PromptVersion != "" {
		base.PromptVersion = in.PromptVersion
	}
	take := func(field string, baseEmpty, inHas bool) bool {
		if !baseEmpty || !inHas || !companyfetch.FieldSourceAllowed(field, src) {
			return false
		}
		base.setFieldSource(field, src)
		return true
	}
	if take(companyfetch.FieldDescription, base.Description == "", in.Description != "") {
		base.Description = in.Description
	}
	if take(companyfetch.FieldIndustry, base.Industry == "", in.Industry != "") {
		base.Industry = in.Industry
	}
	if take(companyfetch.FieldLocation, base.Location == "", in.Location != "") {
		base.Location = in.Location
	}
	if take(companyfetch.FieldWebsiteURL, base.WebsiteURL == "", in.WebsiteURL != "") {
		base.WebsiteURL = in.WebsiteURL
	}
	if take(companyfetch.FieldFoundedYear, base.FoundedYear == 0, in.FoundedYear != 0) {
		base.FoundedYear = in.FoundedYear
	}
	if take(companyfetch.FieldEmployeeCount, base.EmployeeCount == 0, in.EmployeeCount > 0) { // 公的値がある従業員数は basis が違っても上書きしない(#826/#825)
		base.EmployeeCount = in.EmployeeCount
		// 区別が根拠から分からないときは空のまま（連結と決め打たない。SOCAIAGENT-828）。
		base.EmployeeCountBasis = models.NormalizeEmployeeCountBasis(in.EmployeeCountBasis)
	} else if base.EmployeeCount > 0 && base.EmployeeCountBasis == "" {
		base.EmployeeCountBasis = models.EmployeeCountBasisStandalone
	}
	if take(companyfetch.FieldMainBusiness, base.MainBusiness == "", in.MainBusiness != "") {
		base.MainBusiness = in.MainBusiness
	}
	if take(companyfetch.FieldCulture, base.Culture == "", in.Culture != "") {
		base.Culture = in.Culture
	}
	if take(companyfetch.FieldWorkStyle, base.WorkStyle == "", in.WorkStyle != "") {
		base.WorkStyle = in.WorkStyle
	}
	if take(companyfetch.FieldTechStack, base.TechStack == "", in.TechStack != "") {
		base.TechStack = in.TechStack
	}
	if take(companyfetch.FieldWelfareDetails, base.WelfareDetails == "", in.WelfareDetails != "") {
		base.WelfareDetails = in.WelfareDetails
	}
}

func (r *CompanyInfoResult) setFieldSource(field, src string) {
	if r.FieldSources == nil {
		r.FieldSources = map[string]string{}
	}
	r.FieldSources[field] = src
}

// markFieldSources は値のある項目すべての取得元を src として記録する（取得結果をそのまま保存する経路用）。
func (r *CompanyInfoResult) markFieldSources(src string) {
	for field, has := range map[string]bool{
		companyfetch.FieldDescription:    r.Description != "",
		companyfetch.FieldIndustry:       r.Industry != "",
		companyfetch.FieldLocation:       r.Location != "",
		companyfetch.FieldWebsiteURL:     r.WebsiteURL != "",
		companyfetch.FieldFoundedYear:    r.FoundedYear > 0,
		companyfetch.FieldEmployeeCount:  r.EmployeeCount > 0,
		companyfetch.FieldMainBusiness:   r.MainBusiness != "",
		companyfetch.FieldCulture:        r.Culture != "",
		companyfetch.FieldWorkStyle:      r.WorkStyle != "",
		companyfetch.FieldTechStack:      r.TechStack != "",
		companyfetch.FieldWelfareDetails: r.WelfareDetails != "",
	} {
		if has {
			r.setFieldSource(field, src)
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// buildCompanyInfoSearchPrompts は企業情報の検索プロンプトと抽出プロンプトを組み立てる。
// 検索プロンプトはそのまま検索クエリになるので企業名を整え、抽出プロンプトでは囲む（#1970 のレビュー）。
func buildCompanyInfoSearchPrompts(companyName, websiteURL string) (searchPrompt, parseUser string) {
	siteHint := ""
	if websiteURL != "" {
		siteHint = fmt.Sprintf("（参考公式URL: %s）", websiteURL)
	}
	searchPrompt = fmt.Sprintf(
		`日本の企業「%s」%sについて、公開情報から確認できる事実だけを調べてください。対象: 企業概要・業種・公式サイトURL・設立年・従業員数・主要事業・企業文化・勤務スタイル・技術スタック・福利厚生。所在地は調べないでください。従業員数は根拠のある数字だけを書き、連結か単体かが根拠から分かるときだけ明記してください（分からなければ区別を書かない）。有価証券報告書に基づくとは断定しないでください（有報の数字は EDINET の取り込み経由でのみ扱います）。各事実の根拠URLを含めてください。不明な項目は推測せず「不明」と書いてください。非上場企業も含め、公式サイト・採用ページなどから確認できる範囲のみ。`,
		shared.InlinePromptName(companyName), siteHint,
	)
	parseUser = fmt.Sprintf(
		"次の企業について、検索結果の事実のみに基づき次のJSON形式で回答してください。検索結果に無い項目は空文字または0。推測禁止。\n%s%s",
		shared.UntrustedSection(companyName, "企業名"), companyInfoJSONSchema,
	)
	return searchPrompt, parseUser
}

// buildCompanyInfoExtractUser は gBiz の事実テキストからの抽出指示を組み立てる。企業名は囲む（#1970 のレビュー）。
func buildCompanyInfoExtractUser(companyName, websiteURL, factsText string) string {
	return fmt.Sprintf(
		"次の企業（参考URL: %s）について、次の事実テキストのみを根拠にJSON化してください。\n%s%s\n\n事実テキスト:\n%s",
		websiteURL, shared.UntrustedSection(companyName, "企業名"), companyInfoJSONSchema, strings.TrimSpace(factsText),
	)
}

// acquireCheapExtract は gBiz 事実テキストからの安価 Extract（Search なし）。後方互換・テスト用。
func (f *CompanyInfoFetcher) acquireCheapExtract(ctx context.Context, companyName, websiteURL, factsText string) (*CompanyInfoResult, error) {
	if f.llm == nil || f.llm.Client == nil {
		return nil, fmt.Errorf("openai client is nil")
	}

	systemPrompt := prompts.Body(prompts.StageCompanyExtraction, promptVersionFromContext(ctx), prompts.BodyCompanyExtractFacts, companyExtractFactsSystemPrompt)
	userPrompt := buildCompanyInfoExtractUser(companyName, websiteURL, factsText)
	if strings.TrimSpace(factsText) == "" {
		return aiOnlyResult(f.acquireViaAISearch(ctx, companyName, websiteURL))
	}

	raw, model, err := f.llm.ExtractJSONWithSchema(ctx, systemPrompt, userPrompt, CompanyInfoExtractMaxTokens, companyInfoResponseSchema())
	if err != nil {
		return nil, fmt.Errorf("企業情報の取得失敗: %w", err)
	}
	result, err := parseCompanyInfoResult(raw)
	if err != nil {
		return nil, err
	}
	result.Source = companyfetch.SourceLLMExtract
	result.ModelUsed = model
	result.Confidence = companyfetch.ConfidenceMedium
	result.PromptVersion = promptVersionFromContext(ctx)
	// 事実テキストからの抽出でも、所在地は AI の値を採用しない。
	result.Location = ""
	return result, nil
}

// 企業情報の抽出の今の本文。候補の本文は prompts.RegisterCandidateBodies で登録する（#1976）。
// 事実テキスト側の本文は company_info_extract_prompt.go にある（aibench が参照する）。
const companyExtractSearchSystemPrompt = `あなたは企業情報の構造化アシスタントです。検索結果に明示された事実のみをJSON化してください。検索結果に無い項目は空文字または0。モデルの事前知識や推測で埋めてはいけません。従業員数は連結と単体を混ぜず、employee_count_basis に定義を必ず入れる。`

func promptVersionFromContext(ctx context.Context) string {
	assignment := usagectx.PromptVersionFromContext(ctx)
	if assignment.Stage != string(prompts.StageCompanyExtraction) {
		return ""
	}
	return assignment.Version
}

func parseCompanyInfoResult(text string) (*CompanyInfoResult, error) {
	obj, err := companyfetch.ExtractJSONObject(text)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ai response: %w", err)
	}
	var result CompanyInfoResult
	if err := json.Unmarshal([]byte(obj), &result); err != nil {
		return nil, fmt.Errorf("failed to parse company info json: %w", err)
	}
	result.EmployeeCountBasis = models.NormalizeEmployeeCountBasis(result.EmployeeCountBasis)
	// スキーマで縛れない内容(業種の表記ゆれ、年や人数の妥当性)をここで潰す。
	// スキーマ非対応モデルへフォールバックした場合もここを通る。
	sanitizeCompanyInfo(&result)
	return &result, nil
}

func companyInfoFromModel(company *models.Company) *CompanyInfoResult {
	return &CompanyInfoResult{
		Description:        company.Description,
		Industry:           company.Industry,
		Location:           company.Location,
		WebsiteURL:         company.WebsiteURL,
		FoundedYear:        company.FoundedYear,
		EmployeeCount:      company.EmployeeCount,
		EmployeeCountBasis: company.EmployeeCountBasis,
		MainBusiness:       company.MainBusiness,
		Culture:            company.Culture,
		WorkStyle:          company.WorkStyle,
		TechStack:          company.TechStack,
		WelfareDetails:     company.WelfareDetails,
		Source:             company.SourceType,
		SourceURL:          company.SourceURL,
		ModelUsed:          company.LastModelUsed,
		Confidence:         company.LastFetchConfidence,
		PromptVersion:      company.InfoPromptVersion,
		FieldSources:       maps.Clone(company.FieldSources),
	}
}

func markInfoCacheSkip(r *CompanyInfoResult, reason string, budgetExceeded bool) *CompanyInfoResult {
	if r == nil {
		r = &CompanyInfoResult{}
	}
	r.FromCache = true
	r.SkipReason = reason
	r.BudgetExceeded = budgetExceeded
	return r
}

func applyCompanyInfoResult(company *models.Company, result *CompanyInfoResult) {
	// 取得元の表に照らして書いてよい項目だけ書く。公式値(gBiz 等)を AI の結果で上書きしない（SOCAIAGENT-825）。
	// 取得元が無い既存値は、取得元つきの結果では置き換えない（マージの「空欄だけ埋める」、
	// gBiz 再同期の「取得元が無い既存値は残す」と揃える）。取得元不明の結果は従来どおり通す。
	// 出所の無い結果で値を変えたら、元の出所を消す（管理画面の手入力と同じ。値が公的ソースのものではなくなるため。SOCAIAGENT-1002）
	set := func(field string, has, curEmpty, changed bool, apply func()) bool {
		src := result.FieldSources[field]
		cur := company.FieldSources[field]
		officialLocation := field == companyfetch.FieldLocation && (src == companyfetch.FieldSrcHoujin || src == companyfetch.FieldSrcGBiz)
		if !has || (!officialLocation && !curEmpty && cur == "" && src != "") || !companyfetch.FieldSourceMayReplace(field, cur, src) {
			return false
		}
		apply()
		switch {
		case src != "":
			if company.FieldSources == nil {
				company.FieldSources = map[string]string{}
			}
			company.FieldSources[field] = src
		case changed:
			delete(company.FieldSources, field)
		}
		return true
	}
	set(companyfetch.FieldDescription, result.Description != "", company.Description == "", result.Description != company.Description, func() { company.Description = result.Description })
	set(companyfetch.FieldIndustry, result.Industry != "", company.Industry == "", result.Industry != company.Industry, func() { company.Industry = result.Industry })
	set(companyfetch.FieldLocation, result.Location != "", company.Location == "", result.Location != company.Location, func() { company.Location = result.Location })
	set(companyfetch.FieldWebsiteURL, result.WebsiteURL != "", company.WebsiteURL == "", result.WebsiteURL != company.WebsiteURL, func() { company.WebsiteURL = result.WebsiteURL })
	set(companyfetch.FieldFoundedYear, result.FoundedYear > 0, company.FoundedYear == 0, result.FoundedYear != company.FoundedYear, func() { company.FoundedYear = result.FoundedYear })
	set(companyfetch.FieldEmployeeCount, result.EmployeeCount > 0, company.EmployeeCount == 0, result.EmployeeCount != company.EmployeeCount, func() {
		company.EmployeeCount = result.EmployeeCount
		if basis := models.NormalizeEmployeeCountBasis(result.EmployeeCountBasis); basis != "" {
			company.EmployeeCountBasis = basis
		}
	})
	set(companyfetch.FieldMainBusiness, result.MainBusiness != "", company.MainBusiness == "", result.MainBusiness != company.MainBusiness, func() { company.MainBusiness = result.MainBusiness })
	set(companyfetch.FieldCulture, result.Culture != "", company.Culture == "", result.Culture != company.Culture, func() { company.Culture = result.Culture })
	set(companyfetch.FieldWorkStyle, result.WorkStyle != "", company.WorkStyle == "", result.WorkStyle != company.WorkStyle, func() { company.WorkStyle = result.WorkStyle })
	set(companyfetch.FieldTechStack, result.TechStack != "", company.TechStack == "", result.TechStack != company.TechStack, func() { company.TechStack = result.TechStack })
	set(companyfetch.FieldWelfareDetails, result.WelfareDetails != "", company.WelfareDetails == "", result.WelfareDetails != company.WelfareDetails, func() { company.WelfareDetails = result.WelfareDetails })
	// AI が本文を作ったときだけ版を更新する。gBiz だけの再取得では前回 AI が作った本文が
	// 残るので、last_model_used が変わっても、残っている本文の版を消さない。
	if result.PromptVersion != "" {
		company.InfoPromptVersion = result.PromptVersion
	}
}

func buildCompanyFactsText(company *models.Company) string {
	var b strings.Builder
	fmt.Fprintf(&b, "正式名称: %s\n", company.Name)
	if company.CorporateNumber != "" {
		fmt.Fprintf(&b, "法人番号: %s\n", company.CorporateNumber)
	}
	if company.Location != "" {
		fmt.Fprintf(&b, "所在地: %s\n", company.Location)
	}
	if company.WebsiteURL != "" {
		fmt.Fprintf(&b, "公式URL: %s\n", company.WebsiteURL)
	}
	if company.FoundedYear > 0 {
		fmt.Fprintf(&b, "設立年: %d\n", company.FoundedYear)
	}
	if company.EmployeeCount > 0 {
		fmt.Fprintf(&b, "従業員数: %s\n", models.FormatEmployeeCount(company.EmployeeCount, company.EmployeeCountBasis))
	}
	if company.Industry != "" {
		fmt.Fprintf(&b, "業種: %s\n", company.Industry)
	}
	if company.Description != "" {
		fmt.Fprintf(&b, "概要: %s\n", company.Description)
	}
	if company.MainBusiness != "" {
		fmt.Fprintf(&b, "主要事業: %s\n", company.MainBusiness)
	}
	return b.String()
}

// infoFlightKey は企業情報取得の singleflight のキー。商号だけだと、商号が同じで法人番号や所在地が違う別企業が
// 先行側の登記住所・法人番号を共有して自社の行に保存してしまう。取得の入力になる番号と所在地もキーに含める。
func infoFlightKey(c *models.Company) string {
	return normalizeCompanyKey(c.Name) + "\x00" + strings.TrimSpace(c.CorporateNumber) + "\x00" + strings.TrimSpace(c.Location)
}
