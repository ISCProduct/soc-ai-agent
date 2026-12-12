package company

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
)

// claimFakeCrawlRepo は ClaimSource を DB の条件付き UPDATE と同じ条件で模したフェイク。
type claimFakeCrawlRepo struct {
	mu      sync.Mutex
	sources map[uint]*models.CrawlSource
	runs    []models.CrawlRun
	created int
	// createRunGate が非 nil なら、閉じられるまで最初の CreateRun を返さない（実行が長引いている状態を作る）
	createRunGate chan struct{}
	// listBarrier が非 nil なら、全実行体が一覧を取り終えるまで ListDueSources を返さない（競合を確実に起こす）
	listBarrier *sync.WaitGroup
}

func (r *claimFakeCrawlRepo) ListSources() ([]models.CrawlSource, error) { return nil, nil }
func (r *claimFakeCrawlRepo) GetSource(id uint) (*models.CrawlSource, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src, ok := r.sources[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := *src
	return &cp, nil
}
func (r *claimFakeCrawlRepo) CreateSource(*models.CrawlSource) error { return nil }
func (r *claimFakeCrawlRepo) UpdateSource(source *models.CrawlSource) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *source
	r.sources[source.ID] = &cp
	return nil
}
func (r *claimFakeCrawlRepo) ListDueSources(now time.Time) ([]models.CrawlSource, error) {
	r.mu.Lock()
	var out []models.CrawlSource
	for _, s := range r.sources {
		if s.NextRunAt != nil && !s.NextRunAt.After(now) {
			out = append(out, *s)
		}
	}
	r.mu.Unlock()
	if r.listBarrier != nil {
		r.listBarrier.Done()
		r.listBarrier.Wait()
	}
	return out, nil
}
func (r *claimFakeCrawlRepo) ClaimSource(_ context.Context, id uint, now time.Time, lease time.Duration, onlyIfDue bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sources[id]
	if !ok {
		return false, nil
	}
	until := now.Add(lease)
	if onlyIfDue && (s.NextRunAt == nil || s.NextRunAt.After(now)) {
		return false, nil
	}
	if !onlyIfDue && s.NextRunAt != nil && s.NextRunAt.After(now) && !s.NextRunAt.After(until) {
		return false, nil
	}
	s.NextRunAt = &until
	return true, nil
}

// ExtendClaim は DB の「next_run_at が自分の確保時刻のままなら延ばす」条件付き UPDATE を模す。
func (r *claimFakeCrawlRepo) ExtendClaim(_ context.Context, id uint, current, until time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sources[id]
	if !ok || s.NextRunAt == nil || !s.NextRunAt.Equal(current) {
		return false, nil
	}
	s.NextRunAt = &until
	return true, nil
}
func (r *claimFakeCrawlRepo) CreateRun(run *models.CrawlRun) error {
	r.mu.Lock()
	r.created++
	run.ID = uint(r.created)
	gate := r.createRunGate
	first := r.created == 1
	r.mu.Unlock()
	if gate != nil && first {
		<-gate
	}
	return nil
}
func (r *claimFakeCrawlRepo) createdCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.created
}
func (r *claimFakeCrawlRepo) UpdateRun(run *models.CrawlRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = append(r.runs, *run)
	return nil
}
func (r *claimFakeCrawlRepo) ListRuns(uint, int) ([]models.CrawlRun, error) { return nil, nil }

// WithRunLock はロックを取らずに fn を呼ぶ。GET_LOCK を素通りしても ClaimSource だけで二重実行を防げることを確かめるため。
func (r *claimFakeCrawlRepo) WithRunLock(_ context.Context, fn func()) (bool, error) {
	fn()
	return true, nil
}

func newClaimFake(src models.CrawlSource) *claimFakeCrawlRepo {
	return &claimFakeCrawlRepo{sources: map[uint]*models.CrawlSource{src.ID: &src}}
}

func TestRunDueSources_複数の実行体でも1回だけ実行される(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	repo := newClaimFake(models.CrawlSource{
		ID: 1, TargetType: "unsupported_for_test", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &past,
	})
	repo.listBarrier = &sync.WaitGroup{}
	repo.listBarrier.Add(5)
	// 別々のサービス = 別々のタスク（プロセス内の mutex は効かない）
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			NewCrawlService(repo, nil, nil, nil).RunDueSources()
		}()
	}
	wg.Wait()
	if repo.created != 1 {
		t.Fatalf("CreateRun の回数 = %d, want 1", repo.created)
	}
}

func TestRunSource_実行中のソースは手動実行できない(t *testing.T) {
	leased := time.Now().Add(30 * time.Minute) // 確保済み（先送り時間内）
	repo := newClaimFake(models.CrawlSource{
		ID: 1, TargetType: "unsupported_for_test", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &leased,
	})
	_, err := NewCrawlService(repo, nil, nil, nil).RunSource(1)
	if !errors.Is(err, ErrCrawlSourceBusy) {
		t.Fatalf("err = %v, want ErrCrawlSourceBusy", err)
	}
	if repo.created != 0 {
		t.Fatalf("CreateRun の回数 = %d, want 0", repo.created)
	}
}

func TestRunSource_先の予定なら手動実行できる(t *testing.T) {
	future := time.Now().Add(48 * time.Hour)
	repo := newClaimFake(models.CrawlSource{
		ID: 1, TargetType: "unsupported_for_test", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &future,
	})
	if _, err := NewCrawlService(repo, nil, nil, nil).RunSource(1); err != nil {
		t.Fatalf("err = %v", err)
	}
	if repo.created != 1 {
		t.Fatalf("CreateRun の回数 = %d, want 1", repo.created)
	}
}

func TestRunSource_panicでもrunをfailedにし次回時刻を進める(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	// companyRepo が nil のため company クロールは panic する
	repo := newClaimFake(models.CrawlSource{
		ID: 1, Name: "x", TargetType: "company", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &past,
	})
	run, err := NewCrawlService(repo, nil, nil, nil).RunSource(1)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if run.Status != "failed" || run.EndedAt == nil {
		t.Fatalf("run = %+v, want failed で終了時刻あり", run)
	}
	got, _ := repo.GetSource(1)
	if got.NextRunAt == nil || time.Until(*got.NextRunAt) > 24*time.Hour || got.LastRunAt == nil {
		t.Fatalf("next_run_at = %v last_run_at = %v, want 次の定期時刻", got.NextRunAt, got.LastRunAt)
	}
}

func TestRunSource_先送り時間を超えて実行中でも再確保されない(t *testing.T) {
	const lease = 200 * time.Millisecond
	t.Setenv("CRAWL_CLAIM_LEASE", lease.String())
	past := time.Now().Add(-time.Minute)
	repo := newClaimFake(models.CrawlSource{
		ID: 1, TargetType: "unsupported_for_test", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &past,
	})
	repo.createRunGate = make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewCrawlService(repo, nil, nil, nil).RunDueSources()
	}()
	// 先送り時間の3倍待つ。延長されていなければ next_run_at <= now になり再確保される。
	time.Sleep(3 * lease)
	other := NewCrawlService(repo, nil, nil, nil) // 別タスク
	other.RunDueSources()
	if _, err := other.RunSource(1); !errors.Is(err, ErrCrawlSourceBusy) {
		t.Errorf("手動実行 err = %v, want ErrCrawlSourceBusy", err)
	}
	if got := repo.createdCount(); got != 1 {
		t.Errorf("CreateRun の回数 = %d, want 1（実行中に再確保された）", got)
	}
	close(repo.createRunGate)
	<-done
	got, _ := repo.GetSource(1)
	if got.NextRunAt == nil || time.Until(*got.NextRunAt) < time.Minute || got.LastRunAt == nil {
		t.Fatalf("next_run_at = %v, want 終了後は次の定期時刻", got.NextRunAt)
	}
}

func TestRunDueSources_延長されない確保は期限切れで回収される(t *testing.T) {
	const lease = 2 * time.Hour
	past := time.Now().Add(-time.Minute)
	repo := newClaimFake(models.CrawlSource{
		ID: 1, TargetType: "unsupported_for_test", ScheduleType: "daily", ScheduleTime: "02:00",
		IsActive: true, NextRunAt: &past,
	})
	// 3時間前に確保したプロセスが落ち、延長が止まった状態（next_run_at = 1時間前）。
	if ok, _ := repo.ClaimSource(context.Background(), 1, time.Now().Add(-3*time.Hour), lease, false); !ok {
		t.Fatal("前提の確保に失敗")
	}
	NewCrawlService(repo, nil, nil, nil).RunDueSources()
	if got := repo.createdCount(); got != 1 {
		t.Fatalf("CreateRun の回数 = %d, want 1（落ちた実行の確保を回収できていない）", got)
	}
}

func TestCrawlClaimLease(t *testing.T) {
	tests := []struct {
		env  string
		want time.Duration
	}{
		{"", 2 * time.Hour},
		{"3h", 3 * time.Hour},
		{"bad", 2 * time.Hour},
		{"-1h", 2 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			t.Setenv("CRAWL_CLAIM_LEASE", tt.env)
			if got := crawlClaimLease(); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
