package company

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// activeCompaniesRepo は FindAllActive だけを持つ企業リポジトリ（ほかのメソッドは呼ばれない）。
type activeCompaniesRepo struct {
	repository.CompanyRepository
	companies []models.Company
}

func (r *activeCompaniesRepo) FindAllActive(limit, offset int) ([]models.Company, error) {
	if offset >= len(r.companies) {
		return nil, nil
	}
	return r.companies[offset:min(offset+limit, len(r.companies))], nil
}

// costStub はバッチの費用を、呼ばれた回数ごとに返す。
type costStub struct {
	spent    []float64
	calls    int
	features []string
}

func (c *costStub) TotalCostForFeaturesSince(_ context.Context, _ time.Time, features []string) (float64, error) {
	c.features = features
	v := c.spent[min(c.calls, len(c.spent)-1)]
	c.calls++
	return v, nil
}

func newDeadlineCrawlService(n int) *CrawlService {
	companies := make([]models.Company, n)
	for i := range n {
		companies[i] = models.Company{ID: uint(i + 1), Name: "企業", IsActive: true}
	}
	return NewCrawlService(nil, &activeCompaniesRepo{companies: companies}, nil, nil)
}

// サーバー停止（Stop）で、次の企業へ進まずに止め、実行中の呼び出しの ctx も取り消す（SOCAIAGENT-656）。
func TestForEachCompany_StopsOnShutdown(t *testing.T) {
	svc := newDeadlineCrawlService(3)
	var seen []uint
	var firstCanceled bool

	err := svc.forEachActiveCompanyAIPage(200, func(ctx context.Context, c models.Company) error {
		seen = append(seen, c.ID)
		if c.ID == 1 {
			svc.Stop()
			firstCanceled = ctx.Err() != nil
		}
		return nil
	}, "test")

	if !errors.Is(err, errCrawlStopped) {
		t.Fatalf("停止で中断したことが返らない: %v", err)
	}
	if !slices.Equal(seen, []uint{1}) {
		t.Fatalf("停止のあとも次の企業へ進んだ: %v", seen)
	}
	if !firstCanceled {
		t.Fatal("実行中の企業の ctx が取り消されない")
	}
}

// 1社が応答しなくても、企業ごとの期限で打ち切って次の企業へ進む。
func TestForEachCompany_PerCompanyTimeout(t *testing.T) {
	t.Setenv("CRAWL_COMPANY_TIMEOUT_SECONDS", "1")
	svc := newDeadlineCrawlService(2)
	var seen []uint

	started := time.Now()
	err := svc.forEachActiveCompanyAIPage(200, func(ctx context.Context, c models.Company) error {
		seen = append(seen, c.ID)
		if _, ok := ctx.Deadline(); !ok {
			t.Errorf("company=%d の ctx に期限が無い", c.ID)
		}
		if c.ID == 1 {
			<-ctx.Done() // 応答しない相手を待つ
			return ctx.Err()
		}
		return nil
	}, "test")

	if err != nil {
		t.Fatalf("1社の失敗でバッチ全体が失敗した: %v", err)
	}
	if !slices.Equal(seen, []uint{1, 2}) {
		t.Fatalf("期限切れのあと次の企業へ進まない: %v", seen)
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("期限で打ち切られていない: %s", elapsed)
	}
}

// バッチの費用が上限に達したら、次の企業を始めずに止める。上限 0（既定）や AI を呼ばない処理では見ない。
func TestForEachCompany_BatchBudget(t *testing.T) {
	tests := []struct {
		name       string
		maxCost    string
		aiBatch    bool
		spent      []float64
		wantSeen   []uint
		wantBudget bool
	}{
		{name: "上限に達したら止める", maxCost: "1.0", aiBatch: true, spent: []float64{0, 0.4, 1.2}, wantSeen: []uint{1, 2}, wantBudget: true},
		{name: "上限の手前なら最後まで", maxCost: "1.0", aiBatch: true, spent: []float64{0, 0.4, 0.9}, wantSeen: []uint{1, 2, 3}},
		{name: "上限 0（既定）は見ない", maxCost: "", aiBatch: true, spent: []float64{99}, wantSeen: []uint{1, 2, 3}},
		{name: "AI を呼ばない処理は見ない", maxCost: "1.0", aiBatch: false, spent: []float64{99}, wantSeen: []uint{1, 2, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CRAWL_BATCH_MAX_COST_USD", tt.maxCost)
			svc := newDeadlineCrawlService(3)
			cost := &costStub{spent: tt.spent}
			svc.SetBatchCostReader(cost)
			var seen []uint
			fn := func(_ context.Context, c models.Company) error {
				seen = append(seen, c.ID)
				return nil
			}

			var err error
			if tt.aiBatch {
				err = svc.forEachActiveCompanyAIPage(200, fn, "test")
			} else {
				err = svc.forEachActiveCompanyPage(200, fn, "test")
			}

			if got := errors.Is(err, errCrawlBatchBudget); got != tt.wantBudget {
				t.Fatalf("費用の上限での中断 = %v, want %v（err=%v）", got, tt.wantBudget, err)
			}
			if !slices.Equal(seen, tt.wantSeen) {
				t.Fatalf("処理した企業 = %v, want %v", seen, tt.wantSeen)
			}
			if cost.calls > 0 && !slices.Equal(cost.features, crawlBatchAIFeatures) {
				t.Fatalf("集計する機能が違う: %v", cost.features)
			}
		})
	}
}
