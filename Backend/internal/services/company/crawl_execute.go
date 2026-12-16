package company

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/safego"
	"Backend/internal/usagectx"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

func (s *CrawlService) runSource(source *models.CrawlSource, onlyIfDue bool) (*models.CrawlRun, error) {
	if source == nil {
		return nil, errors.New("source not found")
	}
	// next_run_at は datetime(3)。延長時に「自分が書いた値のままか」を等号で比べるため、ミリ秒に揃えて書く。
	now := time.Now().Truncate(time.Millisecond)
	lease := crawlClaimLease()
	claimed, err := s.repo.ClaimSource(context.Background(), source.ID, now, lease, onlyIfDue)
	if err != nil {
		return nil, err
	}
	if !claimed {
		log.Printf("[Crawl] claim skipped source=%d (他の実行体が確保中)", source.ID)
		return nil, ErrCrawlSourceBusy
	}
	stopKeep := s.keepClaim(source.ID, now.Add(lease), lease)
	defer stopKeep()
	run := &models.CrawlRun{
		SourceID:  source.ID,
		Status:    "running",
		Message:   "",
		StartedAt: time.Now(),
	}
	if err := s.repo.CreateRun(run); err != nil {
		return nil, err
	}

	message := ""
	if err := s.executeCrawlRecovered(source); err != nil {
		message = err.Error()
		run.Status = "failed"
	} else {
		run.Status = "success"
		message = "completed"
	}
	run.Message = message
	finished := time.Now()
	run.EndedAt = &finished
	if err := s.repo.UpdateRun(run); err != nil {
		log.Printf("[Crawl] UpdateRun failed source=%d run=%d: %v", source.ID, run.ID, err)
	}

	// 延長を止めてから次回時刻を書く（止める前だと延長が書き戻す余地が残る）。
	stopKeep()
	source.LastRunAt = &finished
	source.NextRunAt = computeNextRun(finished, source)
	if err := s.repo.UpdateSource(source); err != nil {
		log.Printf("[Crawl] UpdateSource failed source=%d: %v", source.ID, err)
	}

	return run, nil
}

// ErrCrawlSourceBusy は他の実行体がソースを確保中で実行しなかったことを表す。
var ErrCrawlSourceBusy = errors.New("このソースは実行中です。しばらくしてから再実行してください")

const defaultCrawlClaimLease = 2 * time.Hour

// crawlClaimLease は確保の有効期間。実行中は keepClaim が延ばし続けるので、クロールの長さではなく
// 「落ちたプロセスの確保を何時間で回収するか」を決める値。CRAWL_CLAIM_LEASE（例: 3h）で変更可。
func crawlClaimLease() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("CRAWL_CLAIM_LEASE")); err == nil && d > 0 {
		return d
	}
	return defaultCrawlClaimLease
}

// keepClaim は実行が終わるまで lease/4 ごとに確保を延ばす。延長が止まれば（プロセスが落ちれば）
// 最後の延長から lease で期限が切れ、定期実行が回収する。返す関数で止め、延長の終了まで待つ（何度呼んでもよい）。
func (s *CrawlService) keepClaim(id uint, held time.Time, lease time.Duration) func() {
	done := make(chan struct{})
	exited := make(chan struct{})
	safego.Go(func() {
		defer close(exited)
		ticker := time.NewTicker(max(lease/4, time.Millisecond))
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				until := time.Now().Truncate(time.Millisecond).Add(lease)
				ok, err := s.repo.ExtendClaim(context.Background(), id, held, until)
				if err != nil {
					// 一時的な DB エラーは次の周期で再試行する（next_run_at が held のままなら延ばせる）。
					log.Printf("[Crawl] claim extend failed source=%d: %v", id, err)
					continue
				}
				if !ok {
					log.Printf("[Crawl] claim lost source=%d (期限切れ後に他の実行体が確保した)", id)
					return
				}
				held = until
			}
		}
	})
	return sync.OnceFunc(func() {
		close(done)
		<-exited
	})
}

// executeCrawlRecovered は panic を失敗に変換し、run が running のまま残らないようにする。
func (s *CrawlService) executeCrawlRecovered(source *models.CrawlSource) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[Crawl] panic を failed にしました source=%d: %v", source.ID, r)
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return s.executeCrawl(source)
}

func (s *CrawlService) executeCrawl(source *models.CrawlSource) error {
	switch source.TargetType {
	case "company":
		return s.executeCompanyCrawl(source)
	case "popular_companies":
		return s.executePopularCompaniesCrawl(source)
	case "job_site_company":
		return s.executeJobSiteCompanyCrawl(source)
	case "job_listing":
		return s.executeJobListingCrawl(source)
	case "mynavi_company":
		return s.executeMynaviCompanyCrawl(source)
	case "openwork_company":
		return s.executeOpenworkCompanyCrawl(source)
	case "fetch_info_all":
		return s.executeFetchInfoAll()
	case "fetch_jobs_all":
		return s.executeFetchJobsAll()
	case "fetch_persona_all":
		return s.executeFetchPersonaAll()
	case "warm_l1_catalog":
		return s.executeWarmL1Catalog()
	case fillCorporateNumbersTarget:
		return s.executeFillCorporateNumbers(source)
	case edinetDailyTarget:
		return s.executeEDINETDaily(source)
	case researchIndexTarget:
		return s.executeResearchIndex()
	case registryVerifyTarget:
		return s.executeVerifyRegistry(source)
	case irCapitalTarget:
		return s.executeIRCapitalRelations(source)
	default:
		return fmt.Errorf("unsupported target_type: %s", source.TargetType)
	}
}

func (s *CrawlService) executeCompanyCrawl(source *models.CrawlSource) error {
	if strings.TrimSpace(source.Name) == "" {
		return errors.New("company name is required for company crawl")
	}
	now := time.Now()
	company, err := s.companyRepo.FindByName(source.Name)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return err
	}
	if company == nil || errors.Is(err, repository.ErrNotFound) {
		newCompany := &models.Company{
			IsActive:        true,
			Name:            source.Name,
			SourceType:      source.SourceType,
			SourceURL:       source.SourceURL,
			SourceFetchedAt: &now,
			IsProvisional:   true,
			DataStatus:      "draft",
		}
		return s.companyRepo.Create(newCompany)
	}
	company.SourceType = source.SourceType
	company.SourceURL = source.SourceURL
	company.SourceFetchedAt = &now
	return s.companyRepo.Update(company)
}

// executeFetchInfoAll は登録済み全企業の基本情報を未取得のもののみ自動取得する。
func (s *CrawlService) executeFetchInfoAll() error {
	if s.infoFetcher == nil {
		return fmt.Errorf("info fetcher not configured")
	}
	return s.forEachActiveCompanyAIPage(200, func(ctx context.Context, company models.Company) error {
		_, err := s.infoFetcher.FetchAndSave(ctx, company.ID, false)
		return err
	}, "fetch_info_all")
}

// executeFetchJobsAll は登録済み全企業の求人情報を未取得のもののみ自動取得する。
func (s *CrawlService) executeFetchJobsAll() error {
	if s.jobFetcher == nil {
		return fmt.Errorf("job fetcher not configured")
	}
	return s.forEachActiveCompanyAIPage(200, func(ctx context.Context, company models.Company) error {
		_, err := s.jobFetcher.FetchAndSaveJobs(ctx, company.ID, false)
		return err
	}, "fetch_jobs_all")
}

// executeFetchPersonaAll は登録済み全企業の人物像を未取得のもののみ自動分析する。
func (s *CrawlService) executeFetchPersonaAll() error {
	if s.jobFetcher == nil {
		return fmt.Errorf("job fetcher not configured")
	}
	return s.forEachActiveCompanyAIPage(200, func(ctx context.Context, company models.Company) error {
		_, err := s.jobFetcher.FetchAndSavePersona(ctx, company.ID, false)
		return err
	}, "fetch_persona_all")
}

// executeWarmL1Catalog は公開マッチングカタログの L1（info+persona）を日次上限で温存する。
func (s *CrawlService) executeWarmL1Catalog() error {
	if s.infoFetcher == nil || s.jobFetcher == nil {
		return fmt.Errorf("info/job fetcher not configured")
	}
	warm := NewCatalogWarmService(s.companyRepo, s.infoFetcher, s.jobFetcher)
	// 停止で取り消す。WarmL1 は内部で ctx の取り消しを見て、次の企業へ進まない
	result, err := warm.WarmL1(s.baseCtx(), L1WarmOptions{
		IncludeInfo:    true,
		IncludePersona: true,
	})
	if err != nil {
		return err
	}
	log.Printf(
		"warm_l1_catalog: processed=%d info_ok=%d persona_ok=%d errors=%d needs=%d",
		result.Processed, result.InfoOK, result.PersonaOK, result.Errors,
		func() int64 {
			if result.Coverage == nil {
				return 0
			}
			return result.Coverage.NeedsWarm
		}(),
	)
	return nil
}

// crawlBatchAIFeatures は企業クロールのバッチが AI を呼ぶときの機能名（api_call_logs.feature）。
// バッチの費用はこの機能の合計で見る。同じ時間帯に利用者の操作で同じ機能を使った分も数えるので、
// 上限は実際より早めに効く（費用を超えない側に倒す）。
var crawlBatchAIFeatures = []string{
	usagectx.FeatureCompanySearch,
	usagectx.FeatureCompanyParse,
	usagectx.FeatureCompanyCrawl,
	usagectx.FeatureCompanyJobFetch,
}

// errCrawlStopped はサーバー停止でバッチを途中で止めたこと。
var errCrawlStopped = errors.New("サーバー停止のため中断しました")

// errCrawlBatchBudget はバッチの費用の上限に達して途中で止めたこと。
var errCrawlBatchBudget = errors.New("バッチの AI 費用の上限に達したため中断しました")

// forEachActiveCompanyPage は有効な企業を順に処理する（AI を呼ばない処理向け。費用の上限は見ない）。
func (s *CrawlService) forEachActiveCompanyPage(pageSize int, fn func(context.Context, models.Company) error, label string) error {
	return s.forEachCompany(pageSize, fn, label, false)
}

// forEachActiveCompanyAIPage は AI を呼ぶバッチ向け。企業ごとに期限を付け、バッチの費用の上限も見る。
func (s *CrawlService) forEachActiveCompanyAIPage(pageSize int, fn func(context.Context, models.Company) error, label string) error {
	return s.forEachCompany(pageSize, fn, label, true)
}

// forEachCompany は有効な企業を順に処理する（SOCAIAGENT-656）。
//   - 企業ごとに期限（CRAWL_COMPANY_TIMEOUT_SECONDS）を付けた ctx を fn に渡す。1社が応答しなくても次へ進む
//   - サーバー停止（Stop）で、次の企業へ進まずに止める。実行中の呼び出しも ctx の取り消しで止まる
//   - checkBudget なら、企業を始める前にバッチ開始からの AI 費用を見て、上限（CRAWL_BATCH_MAX_COST_USD）に
//     達していたら止める。上限 0（既定）なら見ない
func (s *CrawlService) forEachCompany(pageSize int, fn func(context.Context, models.Company) error, label string, checkBudget bool) error {
	if pageSize <= 0 {
		pageSize = 200
	}
	parent := s.baseCtx()
	started := time.Now()
	maxCost := config.CrawlBatchMaxCostUSD()
	companyTimeout := config.CrawlCompanyTimeout()
	var errs []string
	processed := 0
	var stopErr error
pages:
	for offset := 0; ; offset += pageSize {
		companies, err := s.companyRepo.FindAllActive(pageSize, offset)
		if err != nil {
			return fmt.Errorf("企業一覧取得失敗: %w", err)
		}
		if len(companies) == 0 {
			break
		}
		for _, company := range companies {
			if parent.Err() != nil {
				stopErr = errCrawlStopped
				break pages
			}
			if checkBudget && s.batchBudgetExceeded(parent, label, started, maxCost) {
				stopErr = errCrawlBatchBudget
				break pages
			}
			ctx, cancel := context.WithTimeout(parent, companyTimeout)
			err := fn(ctx, company)
			timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
			cancel()
			if err != nil {
				if timedOut {
					// 期限切れは理由と企業 ID だけを残す（個人情報は含まれない）
					log.Printf("%s: company_id=%d timed out after %s", label, company.ID, companyTimeout)
				}
				errs = append(errs, fmt.Sprintf("id=%d: %v", company.ID, err))
			}
			processed++
		}
		if len(companies) < pageSize {
			break
		}
	}
	if len(errs) > 0 {
		log.Printf("%s: %d errors: %s", label, len(errs), strings.Join(errs, "; "))
	}
	log.Printf("%s: processed %d companies, errors=%d", label, processed, len(errs))
	if stopErr != nil {
		log.Printf("%s: interrupted after %d companies: %v", label, processed, stopErr)
		return fmt.Errorf("%s: %d 件を処理したところで%w", label, processed, stopErr)
	}
	// 全件失敗は success 扱いにしない（部分失敗は継続しつつログ済み）
	if processed > 0 && len(errs) == processed {
		return fmt.Errorf("%s: 全 %d 件の処理に失敗しました", label, processed)
	}
	return nil
}

// batchBudgetExceeded はバッチ開始からの AI 費用が上限に達したか。集計できないときは止めない（ログだけ残す）。
func (s *CrawlService) batchBudgetExceeded(ctx context.Context, label string, since time.Time, maxCost float64) bool {
	if maxCost <= 0 || s.batchCost == nil {
		return false
	}
	spent, err := s.batchCost.TotalCostForFeaturesSince(ctx, since, crawlBatchAIFeatures)
	if err != nil {
		log.Printf("%s: batch cost lookup failed: %v", label, err)
		return false
	}
	if spent >= maxCost {
		log.Printf("%s: batch AI cost %.4f USD reached the limit %.4f USD", label, spent, maxCost)
		return true
	}
	return false
}
