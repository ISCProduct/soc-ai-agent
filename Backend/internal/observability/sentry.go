// Package observability はエラートラッキング等の運用計装を提供する（#619 / #1185）。
package observability

import (
	"log/slog"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

// InitSentry は SENTRY_DSN が設定されているときだけ Sentry を初期化する。
// DSN 未設定時は no-op（ローカル開発で依存しない）。
// 戻り値の flush はプロセス終了前に呼ぶこと。
func InitSentry() (flush func(), enabled bool) {
	dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN"))
	if dsn == "" {
		return func() {}, false
	}

	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	if env == "" {
		env = "development"
	}
	release := strings.TrimSpace(os.Getenv("SENTRY_RELEASE"))
	rate := tracesSampleRateFromEnv()

	err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: env,
		Release:     release,
		// SendDefaultPII:false 相当（自動収集の PII を抑える）
		DataCollection: &sentry.DataCollection{
			UserInfo:   sentry.Set(false),
			HTTPBodies: []sentry.BodyType{},
			Cookies:    &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			HTTPHeaders: &sentry.HeaderCollectionConfig{
				Request:  &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionDenyList},
				Response: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionDenyList},
			},
			QueryParams: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionDenyList},
		},
		BeforeSend: scrubEvent,
		// トレース（性能の計測）。Sentry の Performance / Insights 画面はこれが無いと空になる。
		// 送る前に、エラーと同じく認証ヘッダー・Cookie・クエリを落とす。
		EnableTracing:         rate > 0,
		TracesSampler:         tracesSampler(rate),
		BeforeSendTransaction: scrubEvent,
	})
	if err != nil {
		slog.Error("sentry init failed", "error", err)
		return func() {}, false
	}
	slog.Info("sentry enabled", "environment", env, "release", release, "traces_sample_rate", rate)
	return func() {
		sentry.Flush(2 * time.Second)
	}, true
}

// defaultTracesSampleRate は SENTRY_TRACES_SAMPLE_RATE 未設定時に送るトレースの割合。
// 全件送ると Sentry の無料枠をすぐ使い切るため、1割にとどめる。
const defaultTracesSampleRate = 0.1

// tracesSampleRateFromEnv は SENTRY_TRACES_SAMPLE_RATE（0〜1）を読む。
// 読めない値・範囲外は既定値にする（設定ミスでトレースが全件送られたり止まったりしないように）。
func tracesSampleRateFromEnv() float64 {
	v := strings.TrimSpace(os.Getenv("SENTRY_TRACES_SAMPLE_RATE"))
	if v == "" {
		return defaultTracesSampleRate
	}
	rate, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(rate) || rate < 0 || rate > 1 {
		slog.Warn("SENTRY_TRACES_SAMPLE_RATE が不正なため既定値を使う", "value", v, "default", defaultTracesSampleRate)
		return defaultTracesSampleRate
	}
	return rate
}

// untracedPaths は送らないルート。ALB / ECS が数秒おきに叩くため、送ると枠を食うだけになる。
// routes.MetricsSkipper と同じ集合。
var untracedPaths = map[string]bool{"/health": true, "/healthz": true, "/metrics": true}

// tracesSampler は送るトレースを選ぶ。
//   - 上流（frontend）が送ると決めたトレースは続ける。途中で切れると画面で繋がらない
//   - ルートに一致しないリクエスト（スキャン等の404）は生のパスが名前になり種類が無限に増えるので送らない
//   - ヘルスチェックは送らない
func tracesSampler(rate float64) sentry.TracesSampler {
	return func(ctx sentry.SamplingContext) float64 {
		switch ctx.ParentSampled {
		case sentry.SampledTrue:
			return 1
		case sentry.SampledFalse:
			return 0
		}
		if ctx.Span == nil || ctx.Span.Source != sentry.SourceRoute {
			return 0
		}
		if _, path, ok := strings.Cut(ctx.Span.Name, " "); ok && untracedPaths[path] {
			return 0
		}
		return rate
	}
}

// sensitiveHeaders は Sentry へ送ってはいけないリクエストヘッダー（小文字）。
// frontend の `frontend/lib/sentry.ts` の SENSITIVE_HEADERS と同じ集合にすること。
// 片方だけ直して他方を忘れる事故が実際に起きたため、TestSensitiveHeaders_フロントと同期
// が両者の突き合わせで落ちる。
var sensitiveHeaders = map[string]bool{
	"authorization":        true,
	"cookie":               true,
	"x-admin-token":        true,
	"x-user-token":         true,
	"x-company-user-token": true,
	"x-internal-token":     true,
	// CloudFront が本番の全オリジンリクエストへ付ける経路証明トークン(#1407)。
	// distribution の aliases は `*.shukatsu-ai.jp` を含むため、api ドメインを
	// CloudFront 経由で叩けば backend にもこのヘッダー付きで届く。漏れると
	// 公開ALBへの frontend 直叩きで詐称 X-Forwarded-For を署名させられる。
	"x-origin-token": true,
	// 遷移元のクエリ（＝ワンタイムトークン）がそのまま載る。
	"referer": true,
}

// scrubEvent は Sentry 送信前に認証ヘッダー・Cookie・リクエストボディを落とす。
// 履歴書・チャット本文などの個人情報が混入しないようにする（#619）。
func scrubEvent(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if event == nil {
		return nil
	}
	if event.Request != nil {
		event.Request.Cookies = ""
		event.Request.Data = ""
		for key := range event.Request.Headers {
			if sensitiveHeaders[strings.ToLower(key)] {
				delete(event.Request.Headers, key)
			}
		}
		event.Request.QueryString = ""
	}

	// 例外メッセージは素通りする。err.Error() に外部レスポンス本文や AI 出力を
	// そのまま埋めている箇所が実在する（resume_review.go の "rag review failed: %s" など）。
	// 長い本文ほど個人情報を含みやすいので、頭だけ残して切る。
	for i := range event.Exception {
		event.Exception[i].Value = truncateForSentry(event.Exception[i].Value)
	}
	event.Message = truncateForSentry(event.Message)
	return event
}

// maxSentryMessageRunes は例外メッセージとして送る上限。
// 原因の特定には先頭で足り、それ以上は本文の持ち出しになりやすい。
const maxSentryMessageRunes = 300

func truncateForSentry(msg string) string {
	runes := []rune(msg)
	if len(runes) <= maxSentryMessageRunes {
		return msg
	}
	return string(runes[:maxSentryMessageRunes]) + "…(truncated)"
}
