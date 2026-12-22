package observability

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/getsentry/sentry-go"
)

func TestInitSentry_NoDSN(t *testing.T) {
	t.Setenv("SENTRY_DSN", "")
	flush, enabled := InitSentry()
	if enabled {
		t.Fatal("DSN 未設定なのに enabled=true")
	}
	flush() // panicしないこと
}

func TestScrubEvent_RemovesSecrets(t *testing.T) {
	ev := &sentry.Event{
		Request: &sentry.Request{
			Cookies: "session=abc",
			Data:    `{"resume_text":"秘密の職務経歴"}`,
			Headers: map[string]string{
				"Authorization":        "Bearer secret",
				"Cookie":               "a=1",
				"X-Admin-Token":        "admin-secret",
				"X-User-Token":         "user-secret",
				"X-Company-User-Token": "company-secret",
				"X-Internal-Token":     "rag-secret",
				"X-Resume-View":        "test-view",
				// CloudFront は aliases の `*.shukatsu-ai.jp` 経由で api ドメインにも
				// このヘッダーを付けて到達する。Sentry に残ると公開ALBへの frontend
				// 直叩きで詐称 X-Forwarded-For を署名させられる(#1407)。
				"x-origin-token": "cf-secret",
				"Referer":        "https://shukatsu-ai.jp/verify-email?token=ONETIME",
				"X-Request-ID":   "req-keep",
				"Content-Type":   "application/json",
			},
			QueryString: "email=student@example.com",
		},
	}

	out := scrubEvent(ev, nil)
	if out.Request.Cookies != "" {
		t.Errorf("Cookies = %q, want empty", out.Request.Cookies)
	}
	if out.Request.Data != "" {
		t.Fatalf("Data が残っている: %q", out.Request.Data)
	}
	if out.Request.QueryString != "" {
		t.Fatalf("QueryString が残っている: %q", out.Request.QueryString)
	}
	for _, key := range []string{
		"Authorization", "Cookie", "X-Admin-Token", "X-User-Token",
		"X-Company-User-Token", "X-Internal-Token", "X-Resume-View", "x-origin-token", "Referer",
	} {
		if _, ok := out.Request.Headers[key]; ok {
			t.Errorf("%s が残っている", key)
		}
	}
	if got := out.Request.Headers["X-Request-ID"]; got != "req-keep" {
		t.Fatalf("X-Request-ID = %q, want req-keep", got)
	}
}

func TestScrubEvent_NilSafe(t *testing.T) {
	if scrubEvent(nil, nil) != nil {
		t.Fatal("nil event は nil を返すべき")
	}
}

// 例外メッセージには外部レスポンス本文や AI 出力がそのまま入る経路がある
// （resume_review.go の "rag review failed: %s" など）。Request のスクラブだけでは
// 個人情報の混入を防げない。
func TestScrubEvent_例外メッセージを切り詰める(t *testing.T) {
	long := strings.Repeat("あ", maxSentryMessageRunes+50)
	event := &sentry.Event{
		Message:   long,
		Exception: []sentry.Exception{{Value: "rag review failed: " + long}},
	}

	out := scrubEvent(event, nil)

	if utf8.RuneCountInString(out.Exception[0].Value) > maxSentryMessageRunes+len("…(truncated)") {
		t.Errorf("例外メッセージが切り詰められていない: %d文字", utf8.RuneCountInString(out.Exception[0].Value))
	}
	if !strings.HasSuffix(out.Exception[0].Value, "…(truncated)") {
		t.Error("切り詰めたことが分かる印が無い")
	}
	if utf8.RuneCountInString(out.Message) > maxSentryMessageRunes+len("…(truncated)") {
		t.Error("Message が切り詰められていない")
	}
}

func TestScrubEvent_短いメッセージはそのまま(t *testing.T) {
	event := &sentry.Event{Exception: []sentry.Exception{{Value: "db connection failed"}}}
	if got := scrubEvent(event, nil).Exception[0].Value; got != "db connection failed" {
		t.Errorf("短いメッセージまで加工している: %q", got)
	}
}

func TestTracesSampleRateFromEnv(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want float64
	}{
		{"未設定は既定値", "", defaultTracesSampleRate},
		{"指定した値", "0.25", 0.25},
		{"0 でトレースを止められる", "0", 0},
		{"1 は全件", "1", 1},
		{"数値でなければ既定値", "abc", defaultTracesSampleRate},
		{"範囲外は既定値", "1.5", defaultTracesSampleRate},
		{"負数は既定値", "-0.1", defaultTracesSampleRate},
		// NaN は大小比較が両方 false になり範囲チェックをすり抜ける
		{"NaN は既定値", "NaN", defaultTracesSampleRate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SENTRY_TRACES_SAMPLE_RATE", tt.env)
			if got := tracesSampleRateFromEnv(); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTracesSampler(t *testing.T) {
	const rate = 0.3
	span := func(name string, source sentry.TransactionSource) *sentry.Span {
		s := sentry.StartTransaction(t.Context(), name, sentry.WithTransactionSource(source))
		return s
	}
	tests := []struct {
		name string
		ctx  sentry.SamplingContext
		want float64
	}{
		{"通常のルートは設定した率", sentry.SamplingContext{Span: span("GET /api/users/:id", sentry.SourceRoute)}, rate},
		{"ALB のヘルスチェックは送らない", sentry.SamplingContext{Span: span("GET /healthz", sentry.SourceRoute)}, 0},
		{"/health も送らない", sentry.SamplingContext{Span: span("GET /health", sentry.SourceRoute)}, 0},
		{"/metrics も送らない", sentry.SamplingContext{Span: span("GET /metrics", sentry.SourceRoute)}, 0},
		// ルートに一致しない(=スキャン等の404)と生のパスが名前になり種類が無限に増える
		{"ルートに一致しないリクエストは送らない", sentry.SamplingContext{Span: span("GET /wp-login.php", sentry.SourceURL)}, 0},
		{"上流が送らないと伝えても設定した率", sentry.SamplingContext{Span: span("GET /api/me", sentry.SourceRoute), ParentSampled: sentry.SampledFalse}, rate},
		{"上流が送ると伝えても設定した率", sentry.SamplingContext{Span: span("GET /api/me", sentry.SourceRoute), ParentSampled: sentry.SampledTrue}, rate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tracesSampler(rate)(tt.ctx); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
