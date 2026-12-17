package costs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	openaiPkg "Backend/internal/openai"
	"Backend/internal/repositories"
)

// AttachBatchUsage はフォールバックのガードも付ける（SOCAIAGENT-964 のレビュー指摘）。
// ガードが無いとフォールバックは何も言わずに止まる（fail-closed）ので、
// ローカルの推論先が落ちたときに、付けたクライアントだけが OpenAI 側へ逃げられることを確かめる。
func TestAttachBatchUsage_フォールバックのガードを付ける(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"local failure"}}`))
	}))
	var fallbackHits int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&fallbackHits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"from\":\"fallback\"}"}}]}`))
	}))
	t.Cleanup(func() {
		local.Close()
		fallback.Close()
	})

	for _, k := range []string{
		"AI_PROVIDER", "AI_BASE_URL", "AI_FALLBACK_PROVIDER", "AI_FALLBACK_MODEL", "OPENAI_FALLBACK_ENABLED",
		"OPENAI_FALLBACK_MAX_REQUESTS_PER_MINUTE", "OPENAI_DAILY_HARD_LIMIT_USD", "OPENAI_MONTHLY_HARD_LIMIT_USD",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("AI_TEXT_PROVIDER", "local")
	t.Setenv("AI_TEXT_BASE_URL", local.URL)
	t.Setenv("AI_FALLBACK_BASE_URL", fallback.URL)

	// 記録・上限の集計の DB は空の sqlmock（集計できないときのガードは許可側。ここで確かめたいのは付いているかどうか）
	sqlDB, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}

	// ガードが無いと逃げないことは openai 側の TestFallback_NoGuardIsDenied で確かめている
	// （ここで確かめると、ローカルへの再試行の待ちで 30 秒ほどかかる）。
	ai, err := openaiPkg.NewFromEnv("")
	if err != nil {
		t.Fatal(err)
	}
	AttachBatchUsage(ai, repositories.NewAPICallLogRepository(db))
	out, err := ai.ChatCompletionJSON(context.Background(), "sys", "user", 0, 32)
	if err != nil {
		t.Fatalf("AttachBatchUsage を付けてもフォールバックしない（ガードが付いていない）: %v", err)
	}
	if !strings.Contains(out, "fallback") || atomic.LoadInt32(&fallbackHits) != 1 {
		t.Errorf("フォールバック先の応答が返っていない: out=%q hits=%d", out, fallbackHits)
	}
}
