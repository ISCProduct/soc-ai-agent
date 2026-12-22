package company

import (
	"Backend/internal/models"
	"context"
	"errors"
	"log"
	"time"
)

func (s *CrawlService) RunDueSources() {
	// タスクが複数起動していても、定期取得は DB のロックを取れた1本だけが実行する。
	ok, err := s.repo.WithRunLock(context.Background(), s.runDueSources)
	if err != nil {
		log.Printf("[Crawl] run lock failed: %v", err)
		return
	}
	if !ok {
		log.Printf("[Crawl] 別のタスクが定期取得を実行中のためスキップします")
	}
}

func (s *CrawlService) runDueSources() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 起動時にロックを取れず自動作成のジョブを確かめられなかった場合も、ここ（ロックの中）で一度確かめる。
	if !s.defaultsEnsured.Load() {
		s.ensureDefaultSourcesLocked()
	}
	now := time.Now()
	sources, err := s.repo.ListDueSources(now)
	if err != nil {
		log.Printf("[Crawl] ListDueSources failed: %v", err)
		return
	}
	for i := range sources {
		if _, err := s.runSource(&sources[i], true); err != nil && !errors.Is(err, ErrCrawlSourceBusy) {
			log.Printf("[Crawl] runSource failed source=%d: %v", sources[i].ID, err)
		}
	}
}

func isValidTime(value string) bool {
	_, err := time.Parse("15:04", value)
	return err == nil
}

// computeNextRun は schedule_time（HH:MM）を日本時間として、now より後の次回実行時刻を返す。
// 本番のコンテナは UTC なので、now の時刻帯は使わない。日付・曜日・月末も日本時間で決める（SOCAIAGENT-1029）。
// jst は FixedZone なので、コンテナに tzdata が無くても同じ結果になる。
func computeNextRun(now time.Time, source *models.CrawlSource) *time.Time {
	if source == nil {
		return nil
	}
	hourMin, err := time.Parse("15:04", source.ScheduleTime)
	if err != nil {
		return nil
	}
	hour := hourMin.Hour()
	min := hourMin.Minute()
	loc := jst
	now = now.In(loc)
	var next time.Time
	switch source.ScheduleType {
	case "daily":
		next = time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, loc)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
	case "weekly":
		target := time.Weekday(source.ScheduleDay)
		days := (int(target) - int(now.Weekday()) + 7) % 7
		next = time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, loc).AddDate(0, 0, days)
		if !next.After(now) {
			next = next.AddDate(0, 0, 7)
		}
	default: // monthly
		day := source.ScheduleDay
		year, month := now.Year(), now.Month()
		lastDay := lastDayOfMonth(year, month, loc)
		if day > lastDay {
			day = lastDay
		}
		next = time.Date(year, month, day, hour, min, 0, 0, loc)
		if !next.After(now) {
			// 月末日に AddDate(0,1,0) すると月スキップするため、月初基準で翌月へ進める
			nextMonth := time.Date(year, month, 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
			year, month = nextMonth.Year(), nextMonth.Month()
			day = source.ScheduleDay
			lastDay = lastDayOfMonth(year, month, loc)
			if day > lastDay {
				day = lastDay
			}
			next = time.Date(year, month, day, hour, min, 0, 0, loc)
		}
	}
	return &next
}

func lastDayOfMonth(year int, month time.Month, loc *time.Location) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
}

// EnsureDefaultCrawlSources は自動で作る定期取得ジョブ（L1 温存・法人番号の補完・EDINET・RAG への登録）を、
// 無ければ作る。「無いことを確かめてから作る」間に別のタスクが同じことをすると二重に作られるので、
// 定期取得と同じ DB ロックの中で1台だけが行う。取れなかったときは、ロックを持っているタスクが
// 自分の起動時に作っているので何もしない（次の起動で改めて確かめる）。
func (s *CrawlService) EnsureDefaultCrawlSources() {
	ok, err := s.repo.WithRunLock(context.Background(), s.ensureDefaultSourcesLocked)
	if err != nil {
		log.Printf("[Crawl] ensure sources: lock failed: %v", err)
	} else if !ok {
		log.Printf("[Crawl] ensure sources: 別のタスクが実行中のため、次の定期取得の周期で確かめます")
	}
}

// ensureDefaultSourcesLocked は定期取得のロックを持っている前提で、自動作成のジョブを確かめる。
func (s *CrawlService) ensureDefaultSourcesLocked() {
	s.EnsureL1WarmCrawlSource()
	s.EnsureCorporateNumberFillCrawlSource()
	s.EnsureEDINETDailyCrawlSource()
	s.EnsureResearchIndexCrawlSource()
	s.EnsureRegistryVerifyCrawlSource()
	s.defaultsEnsured.Store(true)
}
