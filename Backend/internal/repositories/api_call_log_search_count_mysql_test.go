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
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	inMonth := since.Add(24 * time.Hour)
	rows := []models.APICallLog{
		{Model: "gpt-4o-mini", WebSearchCalls: 1, CalledAt: inMonth},                // 今の Web 検索
		{Model: "gpt-4o-mini", WebSearchCalls: 2, CalledAt: inMonth},                // 1 回の応答で 2 回検索
		{Model: "gpt-4o-mini-search-preview", WebSearchCalls: 0, CalledAt: inMonth}, // 以前の検索モデルの行
		{Model: "gpt-4o-mini", WebSearchCalls: 0, CalledAt: inMonth},                // 検索なしの呼び出し
		{Model: "gpt-4o-mini", WebSearchCalls: 1, CalledAt: since.Add(-time.Hour)},  // 先月
	}
	for i := range rows {
		rows[i].Feature = "company_search"
	}
	// 企業の検索・取得の、ほかの機能の行も数える
	rows = append(rows,
		models.APICallLog{Model: "gpt-4o-mini", WebSearchCalls: 1, Feature: "company_job_fetch", CalledAt: inMonth},
		models.APICallLog{Model: "gpt-4o-mini", WebSearchCalls: 1, Feature: "company_crawl", CalledAt: inMonth},
		models.APICallLog{Model: "gpt-4o-mini", WebSearchCalls: 1, Feature: "company_parse", CalledAt: inMonth},
	)
	// 予算の対象外の機能の検索は数えない（職務経歴書レビューの RAG・機能名の無い行）
	rows = append(rows,
		models.APICallLog{Model: "gpt-4o-mini", WebSearchCalls: 3, Feature: "resume_review", CalledAt: inMonth},
		models.APICallLog{Model: "gpt-4o-mini-search-preview", WebSearchCalls: 0, Feature: "es_review", CalledAt: inMonth},
		models.APICallLog{Model: "gpt-4o-mini", WebSearchCalls: 1, Feature: "unknown", CalledAt: inMonth},
	)
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewAPICallLogRepository(db).CountSearchCallsSince(since)
	if err != nil {
		t.Fatal(err)
	}
	if got != 7 {
		t.Fatalf("当月の企業 Search の回数 = %d, want 7（company_search の 1 + 2 + 以前の検索モデルの行 1、求人・巡回・解析の 1 ずつ。対象外の機能は除く）", got)
	}
}
