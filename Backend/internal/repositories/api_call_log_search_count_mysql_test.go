package repositories

import (
	"os"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

// 実 MySQL で、企業 Search の月次予算の回数が、web_search ツールの回数（web_search_calls）を数えることを確かめる（SOCAIAGENT-992）。
// 今の Web 検索は Responses API の web_search ツールで、行のモデル名は gpt-4o-mini などになる。
// モデル名に search を含む以前の行（web_search_calls が 0）は、今までどおり 1 件として数える。
//
// 数える行・数えない行の web_search_calls を、行ごとに違う 2 のべき（1, 2, 4, 8, …）にする。
// 合計から、どの行を数えたかが一通りに決まるので、数え違いが打ち消し合って合計だけ合うことがない。

var searchBudgetTestFeatures = []string{"company_search", "company_job_fetch", "company_crawl", "company_parse", "company_research_ondemand_fill"}

func TestCountSearchCallsSince_CountsWebSearchCallsMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "search_count")
	// 使い捨てのテスト用データベースにだけ表を作る（本番のスキーマは migrations が正）。
	if err := db.AutoMigrate(&models.APICallLog{}); err != nil {
		t.Fatal(err)
	}
	repo := NewAPICallLogRepository(db)
	// 予算と同じく、日本時間の月初から数える
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, jst)

	t.Run("行が無ければ 0", func(t *testing.T) {
		got, err := repo.CountSearchCallsSince(since, searchBudgetTestFeatures)
		if err != nil || got != 0 {
			t.Fatalf("got = %d, err = %v, want 0", got, err)
		}
	})

	inMonth := since.Add(24 * time.Hour)
	type row struct {
		feature, model string
		calls          int
		at             time.Time
		counted        int64 // 数える回数（数えない行は 0）
	}
	// 以前の検索モデルの行（1 回と数える）だけが 1 を受け持つので、ほかの行は 2 から始める
	rows := []row{
		{"company_search", "gpt-4o-mini-search-preview", 0, inMonth, 1}, // 以前の検索モデルの行は 1 回
		{"company_search", "gpt-4o-mini", 2, inMonth, 2},
		{"company_search", "gpt-4o-mini", 0, inMonth, 0}, // 検索なしの呼び出し
		{"company_job_fetch", "gpt-4o-mini", 4, inMonth, 4},
		{"company_crawl", "gpt-4o-mini", 8, inMonth, 8},
		{"company_parse", "gpt-4o-mini", 16, inMonth, 16},
		{"company_research_ondemand_fill", "gpt-4o-mini", 32, inMonth, 32},
		{"company_search", "gpt-4o-mini", 64, since, 64},                       // 月初ちょうどは当月
		{"company_search", "gpt-4o-mini", 128, since.Add(-time.Second), 0},     // 月初の 1 秒前は先月
		{"company_search", "gpt-4o-mini", 256, since.UTC().Add(-time.Hour), 0}, // UTC では 11/30 の 14 時（先月）
		// 予算の対象外の機能は数えない（職務経歴書レビューの RAG・管理画面の取り直し・機能名の無い行）
		{"resume_review", "gpt-4o-mini", 512, inMonth, 0},
		{"company_vector_reembed", "gpt-4o-mini", 1024, inMonth, 0},
		{"unknown", "gpt-4o-mini", 2048, inMonth, 0},
		{"es_review", "gpt-4o-mini-search-preview", 0, inMonth, 0},
	}
	var want int64
	for _, r := range rows {
		log := models.APICallLog{Feature: r.feature, Model: r.model, WebSearchCalls: r.calls, CalledAt: r.at}
		if err := db.Create(&log).Error; err != nil {
			t.Fatal(err)
		}
		want += r.counted
	}

	got, err := repo.CountSearchCallsSince(since, searchBudgetTestFeatures)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("当月の企業 Search の回数 = %d, want %d（対象の機能の当月の web_search_calls の合計＋以前の検索モデルの行の 1。差 %d）", got, want, got-want)
	}

	t.Run("機能が空なら 0", func(t *testing.T) {
		got, err := repo.CountSearchCallsSince(since, nil)
		if err != nil || got != 0 {
			t.Fatalf("got = %d, err = %v, want 0", got, err)
		}
	})
}
