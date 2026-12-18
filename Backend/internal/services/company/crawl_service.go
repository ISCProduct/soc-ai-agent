package company

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type CrawlService struct {
	repo        repository.CrawlRepository
	companyRepo repository.CompanyRepository
	popularRepo repository.CompanyPopularityRepository
	aiClient    *openai.Client
	jobFetcher  *JobFetchService
	infoFetcher *CompanyInfoFetcher
	// numberFinder は法人番号の補完に使う（未設定なら補完ジョブは作らない）
	numberFinder corporateNumberFinder
	// edinet / researchRepo は EDINET の取り込みに使う（未設定なら取り込みジョブは作らない）
	edinet       edinetFetcher
	researchRepo repository.CompanyResearchRepository
	// edinetRelations は有報の「関係会社の状況」の保存に使う（未設定なら関係会社は取り込まない。SOCAIAGENT-1001）
	edinetRelations edinetRelationStore
	// indexer は企業研究AIの文章を RAG に登録する
	indexer researchIndexer
	// registryFinder は登記照合（verify_registry。SOCAIAGENT-617）に使う（未設定なら照合ジョブは作らない）
	registryFinder registryFinder
	mu             sync.Mutex
	// defaultsEnsured は自動作成のジョブを確かめ終えたか（起動時にロックを取れなかったら定期取得の中で確かめる）
	defaultsEnsured atomic.Bool
	// stopCtx はバッチの親。Stop（サーバー停止）で取り消し、次の企業へ進まず実行中の呼び出しも止める（SOCAIAGENT-656）
	stopCtx context.Context
	stop    context.CancelFunc
	// batchCost はバッチの費用の上限の判定に使う（未設定なら判定しない）
	batchCost batchCostReader
	// irStore は IR・プレスリリースからの資本関係の保存先（SOCAIAGENT-1002。未設定なら取り込みジョブは失敗で終わる）
	irStore irCapitalStore
}

// batchCostReader は、指定した機能の、ある時刻以降の AI の費用（USD）を返す（APICallLogRepository）。
type batchCostReader interface {
	TotalCostForFeaturesSince(ctx context.Context, since time.Time, features []string) (float64, error)
}

func NewCrawlService(repo repository.CrawlRepository, companyRepo repository.CompanyRepository, popularRepo repository.CompanyPopularityRepository, aiClient *openai.Client) *CrawlService {
	stopCtx, stop := context.WithCancel(context.Background())
	return &CrawlService{repo: repo, companyRepo: companyRepo, popularRepo: popularRepo, aiClient: aiClient, stopCtx: stopCtx, stop: stop}
}

// Stop はサーバー停止のときに呼ぶ。実行中のバッチは次の企業へ進まず、実行中の AI 呼び出しも取り消す。
// 止めたバッチは次回の実行で続きから取り直す（未取得のものだけを取るので、二重には取らない）。
// 取り消しは戻せない（以後このサービスのバッチはすぐ止まる）。プロセスを止めるときだけ呼ぶこと。
func (s *CrawlService) Stop() {
	if s != nil && s.stop != nil {
		s.stop()
	}
}

// SetBatchCostReader はバッチの費用の上限（CRAWL_BATCH_MAX_COST_USD）の判定に使う集計元を設定する。
func (s *CrawlService) SetBatchCostReader(r batchCostReader) { s.batchCost = r }

// baseCtx はバッチの親 context。Stop で取り消される。
func (s *CrawlService) baseCtx() context.Context {
	if s.stopCtx == nil {
		return context.Background()
	}
	return s.stopCtx
}

func (s *CrawlService) SetJobFetcher(f *JobFetchService)     { s.jobFetcher = f }
func (s *CrawlService) SetInfoFetcher(f *CompanyInfoFetcher) { s.infoFetcher = f }

type CrawlSourcePayload struct {
	Name         string `json:"name"`
	TargetType   string `json:"target_type"`
	SourceType   string `json:"source_type"`
	SourceURL    string `json:"source_url"`
	ScheduleType string `json:"schedule_type"`
	ScheduleDay  *int   `json:"schedule_day"`
	ScheduleTime string `json:"schedule_time"`
	IsActive     *bool  `json:"is_active"`
}

func (s *CrawlService) ListSources() ([]models.CrawlSource, error) {
	return s.repo.ListSources()
}

func (s *CrawlService) ListRuns(sourceID uint, limit int) ([]models.CrawlRun, error) {
	return s.repo.ListRuns(sourceID, limit)
}

func (s *CrawlService) CreateSource(payload CrawlSourcePayload) (*models.CrawlSource, error) {
	if payload.ScheduleDay == nil {
		return nil, errors.New("schedule_day is required")
	}
	source := &models.CrawlSource{
		Name:         strings.TrimSpace(payload.Name),
		TargetType:   strings.TrimSpace(payload.TargetType),
		SourceType:   strings.TrimSpace(payload.SourceType),
		SourceURL:    strings.TrimSpace(payload.SourceURL),
		ScheduleType: strings.TrimSpace(payload.ScheduleType),
		ScheduleDay:  *payload.ScheduleDay,
		ScheduleTime: strings.TrimSpace(payload.ScheduleTime),
		IsActive:     true,
	}
	if payload.IsActive != nil {
		source.IsActive = *payload.IsActive
	}
	if err := validateCrawlSource(source); err != nil {
		return nil, err
	}
	next := computeNextRun(time.Now(), source)
	source.NextRunAt = next
	if err := s.repo.CreateSource(source); err != nil {
		return nil, err
	}
	return source, nil
}

func (s *CrawlService) UpdateSource(id uint, payload CrawlSourcePayload) (*models.CrawlSource, error) {
	source, err := s.repo.GetSource(id)
	if err != nil {
		return nil, err
	}
	if payload.Name != "" {
		source.Name = strings.TrimSpace(payload.Name)
	}
	if payload.TargetType != "" {
		source.TargetType = strings.TrimSpace(payload.TargetType)
	}
	if payload.SourceType != "" {
		source.SourceType = strings.TrimSpace(payload.SourceType)
	}
	if payload.SourceURL != "" {
		source.SourceURL = strings.TrimSpace(payload.SourceURL)
	}
	if payload.ScheduleType != "" {
		source.ScheduleType = strings.TrimSpace(payload.ScheduleType)
	}
	if payload.ScheduleDay != nil {
		source.ScheduleDay = *payload.ScheduleDay
	}
	if payload.ScheduleTime != "" {
		source.ScheduleTime = strings.TrimSpace(payload.ScheduleTime)
	}
	if payload.IsActive != nil {
		source.IsActive = *payload.IsActive
	}
	if err := validateCrawlSource(source); err != nil {
		return nil, err
	}
	source.NextRunAt = computeNextRun(time.Now(), source)
	if err := s.repo.UpdateSource(source); err != nil {
		return nil, err
	}
	return source, nil
}

func (s *CrawlService) RunSource(id uint) (*models.CrawlRun, error) {
	source, err := s.repo.GetSource(id)
	if err != nil {
		return nil, err
	}
	return s.runSource(source, false)
}

// EnsureL1WarmCrawlSource は日次 L1 温存ジョブが無ければ作成する（#586）。
func (s *CrawlService) EnsureL1WarmCrawlSource() {
	sources, err := s.repo.ListSources()
	if err != nil {
		log.Printf("ensure warm_l1_catalog: list failed: %v", err)
		return
	}
	for _, src := range sources {
		if src.TargetType == "warm_l1_catalog" {
			return
		}
	}
	timeOfDay := strings.TrimSpace(os.Getenv("L1_WARM_SCHEDULE_TIME"))
	if timeOfDay == "" {
		timeOfDay = "03:00"
	}
	source := &models.CrawlSource{
		Name:         "L1 catalog daily warm",
		TargetType:   "warm_l1_catalog",
		SourceType:   "manual",
		ScheduleType: "daily",
		ScheduleDay:  0,
		ScheduleTime: timeOfDay,
		IsActive:     true,
	}
	if err := validateCrawlSource(source); err != nil {
		log.Printf("ensure warm_l1_catalog: invalid: %v", err)
		return
	}
	now := time.Now()
	source.NextRunAt = computeNextRun(now, source)
	if err := s.repo.CreateSource(source); err != nil {
		log.Printf("ensure warm_l1_catalog: create failed: %v", err)
		return
	}
	log.Printf("ensure warm_l1_catalog: created id=%d next_run_at=%v", source.ID, source.NextRunAt)
}

func validateCrawlSource(source *models.CrawlSource) error {
	if strings.TrimSpace(source.Name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(source.TargetType) == "" {
		return errors.New("target_type is required")
	}
	urlRequiredTypes := map[string]bool{
		"popular_companies": true,
		"job_site_company":  true,
		"job_listing":       true,
		"mynavi_company":    true,
		"openwork_company":  true,
	}
	allTypes := []string{"company", "popular_companies", "job_site_company", "job_listing", "mynavi_company", "openwork_company", "fetch_info_all", "fetch_jobs_all", "fetch_persona_all", "warm_l1_catalog", fillCorporateNumbersTarget, edinetDailyTarget, researchIndexTarget, registryVerifyTarget, irCapitalTarget}
	validType := false
	for _, t := range allTypes {
		if source.TargetType == t {
			validType = true
			break
		}
	}
	if !validType {
		return fmt.Errorf("target_type must be one of: %s", strings.Join(allTypes, ", "))
	}
	if urlRequiredTypes[source.TargetType] && strings.TrimSpace(source.SourceURL) == "" {
		return fmt.Errorf("source_url is required for %s", source.TargetType)
	}
	if raw := strings.TrimSpace(source.SourceURL); raw != "" {
		if err := checkFetchURL(raw); err != nil {
			return err
		}
	}
	if source.ScheduleType != "daily" && source.ScheduleType != "weekly" && source.ScheduleType != "monthly" {
		return errors.New("schedule_type must be daily, weekly or monthly")
	}
	if source.ScheduleType == "weekly" {
		if source.ScheduleDay < 0 || source.ScheduleDay > 6 {
			return errors.New("schedule_day must be 0-6 for weekly")
		}
	}
	if source.ScheduleType == "monthly" {
		if source.ScheduleDay < 1 || source.ScheduleDay > 31 {
			return errors.New("schedule_day must be 1-31 for monthly")
		}
	}
	if source.ScheduleTime == "" || !isValidTime(source.ScheduleTime) {
		return errors.New("schedule_time must be HH:MM")
	}
	return nil
}

// Exported wrapper for testing from external packages.
func ValidateCrawlSource(source *models.CrawlSource) error { return validateCrawlSource(source) }
