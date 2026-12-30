package openai

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"Backend/internal/usagectx"

	openai "github.com/sashabaranov/go-openai"
)

// defaultOpenAIBaseURL は OpenAI 本家のエンドポイント。
const defaultOpenAIBaseURL = "https://api.openai.com/v1"

// localPlaceholderAPIKey はローカル推論先へ送るダミーキー。
// OpenAI 互換サーバーは値を検証しないが、Authorization ヘッダーが無いと 401 を返す実装が
// あるため空文字にはしない。
const localPlaceholderAPIKey = "local"

// providerLocal / providerOpenAI は AI_*_PROVIDER の受け付ける値。
const (
	providerOpenAI = "openai"
	providerLocal  = "local"
)

// ErrAIUnavailable は AI プロバイダが利用できないことを表す（#1293）。
//
// OPENAI_API_KEY 未設定でもサーバーは起動し、AI を使わない機能
// （企業検索・企業一覧・マッチング・選考管理・求人・キャッシュ済み説明）は動作する。
// AI を必要とする呼び出しだけがこのエラーで縮退する。
// メッセージに env 名や設定値を含めない。学生向けのレスポンスへそのまま流れる経路があるため
// （詳細は起動ログの slog.Warn を見る）。
var ErrAIUnavailable = errors.New("ai provider unavailable")

// Usage は1回のAIコールの使用量。
//
// Provider / ViaFallback を含めるのは、api_call_logs を「OpenAI への課金額」として
// 使えるようにするため（#1293）。これが無いと無料のローカル推論が課金額に混ざり、
// フォールバックの USD 上限が通常の OpenAI 利用と同じ財布になる。
type Usage struct {
	Model            string
	PromptTokens     int
	CompletionTokens int
	Provider         string // "openai" / "local"
	ViaFallback      bool   // ローカル障害時のフォールバックで処理されたか

	// 配賦軸（#1294）。機能別・組織別にコストを割るために記録する。
	// Feature は context から取るため、呼び出し元が usagectx.WithFeature を
	// 通していない経路は "unknown" になる（その件数が計測漏れの指標）。
	Feature        string
	PromptStage    string
	PromptVersion  string
	PromptABGroup  string // A/B で割り当てた版。対象外なら空（#1976）
	UserID         *uint  // 実行主体。バッチ経路は nil
	OrganizationID *uint  // 配賦先の学校/企業。解決できなければ nil
	AudioSeconds   float64
	Characters     int // TTS の入力文字数(rune)。トークン課金でない経路の課金単位
	LatencyMs      int
	CacheHit       bool
	// WebSearchCalls は web_search ツールの呼び出し回数。
	// ツール料はトークン単価の表では表せないため、生の回数を残して
	// 単価が変わっても後から再計算できるようにする（音声の秒数・文字数と同じ方針）。
	WebSearchCalls int
}

// AudioUsage は音声経路（STT / TTS）1回ぶんの使用量（#1294）。
//
// これらのレスポンスにはトークン使用量が入らないため、呼び出し側が持っている
// 単位（音声の秒数・入力文字数）で記録する。秒数の見積もりはフロントの録音設定に
// 依存するので、算出はクライアントではなく呼び出し側（interview サービス）が行う。
type AudioUsage struct {
	Model        string
	AudioSeconds float64
	Characters   int
	Latency      time.Duration
	// Provider は OpenAI 以外で読み上げた行（Amazon Polly）の提供元。空なら音声の Provider（SOCAIAGENT-999）。
	Provider string
}

// ReportAudioUsage は STT / TTS の使用量を記録する（#1294）。
//
// トークンが返らない経路のため reportUsage とは別入口にする。機能名と実行主体は
// 他の経路と同じく context から取るので、呼び出し側は usagectx.WithFeature を通すこと。
func (cli *Client) ReportAudioUsage(ctx context.Context, u AudioUsage) {
	if cli == nil || cli.OnUsage == nil {
		return
	}
	userID, orgID := usagectx.Actor(ctx)
	promptVersion := usagectx.PromptVersionFromContext(ctx)
	provider := cli.audioProvider
	if u.Provider != "" {
		provider = u.Provider
	}
	cli.emit(Usage{
		Model:          u.Model,
		Provider:       provider,
		Feature:        usagectx.Feature(ctx),
		PromptStage:    promptVersion.Stage,
		PromptVersion:  promptVersion.Version,
		PromptABGroup:  promptVersion.Group,
		UserID:         userID,
		OrganizationID: orgID,
		AudioSeconds:   u.AudioSeconds,
		Characters:     u.Characters,
		LatencyMs:      int(u.Latency.Milliseconds()),
	})
}

// ProxyUsage は Backend 以外（RAGサービス）が実行した生成1リクエスト分の使用量(#1533)。
//
// ES添削/リライトの生成は RAG に一本化したため、Backend の SDK 経路を通らない。
// RAG は api_call_logs を持たないので、機能別コストの内訳はレスポンスで受け取った
// トークン量をここから記録するしかない。
type ProxyUsage struct {
	Model            string
	PromptTokens     int
	CompletionTokens int
	// WebSearchCalls は RAG が web_search ツールを使った回数（ツール料。SOCAIAGENT-555）
	WebSearchCalls int
	Latency        time.Duration
}

// ReportProxyUsage は RAG が実行した生成の使用量を記録する(#1533)。
//
// 機能名と実行主体は他の経路と同じく context から取るので、呼び出し側は
// usagectx.WithFeature を通すこと。課金先は RAG が直接叩く OpenAI になる。
func (cli *Client) ReportProxyUsage(ctx context.Context, u ProxyUsage) {
	if cli == nil || cli.OnUsage == nil {
		return
	}
	userID, orgID := usagectx.Actor(ctx)
	promptVersion := usagectx.PromptVersionFromContext(ctx)
	cli.emit(Usage{
		Model:            u.Model,
		Provider:         providerOpenAI,
		Feature:          usagectx.Feature(ctx),
		PromptStage:      promptVersion.Stage,
		PromptVersion:    promptVersion.Version,
		PromptABGroup:    promptVersion.Group,
		UserID:           userID,
		OrganizationID:   orgID,
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		WebSearchCalls:   u.WebSearchCalls,
		LatencyMs:        int(u.Latency.Milliseconds()),
	})
}

// usageReport は reportUsage への入力。引数が増えたため構造体にする（DesignDoc §4）。
type usageReport struct {
	provider         string
	model            string
	promptTokens     int
	completionTokens int
	latency          time.Duration
	audioSeconds     float64
	cacheHit         bool
	// webSearchCalls は web_search ツールを使った回数(通常 0 か 1)。
	// このツールはトークンとは別に1コール単位で課金されるため、
	// トークンだけでは実費を再現できない(#1124)。
	webSearchCalls int
}

// UsageHook はAPIコール成功時に呼ばれるコールバック。
type UsageHook func(Usage)

// Client は go-openai SDK をラップします。
//
// テキスト生成 / 埋め込み / 音声の3系統はそれぞれ独立に推論先を切り替えられる（#1293）。
// いずれも OpenAI 互換 API を共通インターフェースとして扱うため、Ollama / llama.cpp /
// vLLM / LocalAI / 社内 brain のどれにも密結合しない。
type Client struct {
	c            *openai.Client // テキスト生成用
	embedC       *openai.Client // 埋め込み用（AI_EMBEDDING_* 未設定時は c と同じ設定）
	DefaultModel string
	// EmbeddingModel は AI_EMBEDDING_MODEL / OPENAI_EMBEDDING_MODEL の解決結果。
	EmbeddingModel string

	apiKey string
	// textKey / embeddingKey / audioKey は系統ごとに送る API キー。local はダミー値になる。
	textKey          string
	embeddingKey     string
	audioKey         string
	baseURL          string
	embeddingBaseURL string
	audioBaseURL     string

	textProvider      string
	embeddingProvider string
	audioProvider     string

	// *Available は「その系統が呼び出せる状態か」。false の呼び出しは ErrAIUnavailable で縮退する。
	textAvailable      bool
	embeddingAvailable bool
	audioAvailable     bool

	// fallbacks は系統名 -> フォールバック用トランスポート。
	// ローカル推論先を使う系統にだけ設定される（#1293）。
	fallbacks map[string]*fallbackTransport

	OnUsage UsageHook // オプション: コール成功時にトークン使用量を通知
}

// emit は OnUsage へ通知する。機能名が無い（unknown）ときだけ、呼び出し元を1行ログに出す（SOCAIAGENT-1082）。
// 既定の機能名は付けない（#1993。unknown の件数が付け忘れの指標）。出すのは file:line とモデル名だけで、本文は出さない。
func (cli *Client) emit(u Usage) {
	if u.Feature == usagectx.FeatureUnknown {
		file, line := usageCaller()
		log.Printf("[ai-usage] feature=unknown caller=%s:%d model=%s", file, line, u.Model)
	}
	cli.OnUsage(u)
}

// usageCaller は internal/openai（記録層・SDK ラッパー）の外にある最初の呼び出し元を返す。
// テストファイルは呼び出し元として扱う。見つからなければ "unknown", 0。
func usageCaller() (string, int) {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		dir := filepath.ToSlash(filepath.Dir(f.File))
		inOpenAI := strings.HasSuffix(dir, "/internal/openai") && !strings.HasSuffix(f.File, "_test.go")
		if f.File != "" && !inOpenAI && !strings.HasPrefix(f.Function, "runtime.") {
			return trimBackendPath(f.File), f.Line
		}
		if !more {
			return "unknown", 0
		}
	}
}

// trimBackendPath はビルド環境の絶対パスを落として Backend/ 以下だけにする。
func trimBackendPath(file string) string {
	file = filepath.ToSlash(file)
	if i := strings.LastIndex(file, "/internal/"); i >= 0 {
		return file[i+1:]
	}
	if i := strings.LastIndex(file, "/cmd/"); i >= 0 {
		return file[i+1:]
	}
	return filepath.Base(file)
}

// reportUsage は使用量を OnUsage に通知する。
// provider と「フォールバック経由か」をここで一括して埋める。
func (cli *Client) reportUsage(ctx context.Context, r usageReport) {
	if cli == nil || cli.OnUsage == nil {
		return
	}
	viaFallback := fallbackUsed(ctx)
	provider := r.provider
	if viaFallback {
		// フォールバックで処理されたなら課金先は OpenAI
		provider = providerOpenAI
	}
	userID, orgID := usagectx.Actor(ctx)
	promptVersion := usagectx.PromptVersionFromContext(ctx)
	cli.emit(Usage{
		Model:            r.model,
		PromptTokens:     r.promptTokens,
		CompletionTokens: r.completionTokens,
		Provider:         provider,
		ViaFallback:      viaFallback,
		Feature:          usagectx.Feature(ctx),
		PromptStage:      promptVersion.Stage,
		PromptVersion:    promptVersion.Version,
		PromptABGroup:    promptVersion.Group,
		UserID:           userID,
		OrganizationID:   orgID,
		AudioSeconds:     r.audioSeconds,
		LatencyMs:        int(r.latency.Milliseconds()),
		CacheHit:         r.cacheHit,
		WebSearchCalls:   r.webSearchCalls,
	})
}

var (
	// openaiPromptCacheHitRate は以前は prometheus メトリクスでしたが、CI の依存管理簡素化のため無効化しています。
	// 将来必要なら prometheus を再導入してください。
	openaiPromptCacheHitRate interface{} = nil
)

// firstNonEmpty は最初の空でない値を返す。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// providerFromEnv は AI_*_PROVIDER を読む。未設定・不正値は openai（現行動作）にフォールバックする。
func providerFromEnv(key string) string {
	switch strings.ToLower(firstNonEmpty(os.Getenv(key))) {
	case providerLocal:
		return providerLocal
	case "", providerOpenAI:
		return providerOpenAI
	default:
		slog.Warn("unknown AI provider, falling back to openai", "env", key, "value", os.Getenv(key))
		return providerOpenAI
	}
}

// resolveBaseURL は系統ごとの base URL を決める。
// local プロバイダは推論先が分からないと成立しないため、base URL 未設定はエラーにする。
// resolveBaseURL は系統ごとの base URL を決める。
// 第2戻り値は「その系統の base URL が env で明示指定されたか」。
// 明示指定なら operator が意図してその宛先へ送っているとみなし、実キーを渡す（プロキシ用途）。
func resolveBaseURL(
	provider, baseURLEnv, fallbackProvider, fallbackURL string, fallbackExplicit bool,
) (baseURL string, explicit bool, err error) {
	if v := firstNonEmpty(os.Getenv(baseURLEnv)); v != "" {
		// openai プロバイダでも base URL の差し替えは許す（プロキシ・Azure 互換ゲートウェイ等）
		lower := strings.ToLower(v)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			// scheme 無しは相対URLとして扱われ、最初の AI 呼び出しで分かりにくく落ちる
			return "", false, fmt.Errorf("%s は http:// または https:// で始まる必要があります: %q", baseURLEnv, v)
		}
		return strings.TrimRight(v, "/"), true, nil
	}

	// 継承元と provider が同じなら base URL も継承する。
	// provider が違う場合に継承すると「テキストはローカル、埋め込みだけ OpenAI」という
	// 明示指定が黙って無視されるため、そのときは継承しない。
	if provider == fallbackProvider && fallbackURL != "" {
		return strings.TrimRight(fallbackURL, "/"), fallbackExplicit, nil
	}
	if provider == providerLocal {
		// local は推論先が分からないと成立しない
		return "", false, fmt.Errorf("%s=%s には %s が必要です", providerEnvName(baseURLEnv), providerLocal, baseURLEnv)
	}
	return defaultOpenAIBaseURL, false, nil
}

// providerEnvName は base URL の env 名から対応する PROVIDER env 名を導く（エラーメッセージ用）。
func providerEnvName(baseURLEnv string) string {
	return strings.TrimSuffix(baseURLEnv, "_BASE_URL") + "_PROVIDER"
}

// NewFromEnv は環境変数からクライアントを構築する。
//
// OPENAI_API_KEY が無くてもエラーにしない（#1293）。OpenAI を使う系統は
// *Available=false となり、その系統の呼び出しだけが ErrAIUnavailable で縮退する。
// local プロバイダはキー不要なので、キー無しでも通常どおり動作する。
// エラーを返すのは設定自体が成立しない場合（local なのに base URL が無い等）だけ。
func NewFromEnv(optionalModel string) (*Client, error) {
	textProvider := providerFromEnv("AI_TEXT_PROVIDER")
	// 埋め込み・音声は provider 未指定ならテキストの provider を継承する。
	// base URL だけ継承して provider が openai のままだと、ローカル推論先へ
	// OpenAI の実キーを送ることになる（#1293 レビュー指摘）。
	embeddingProvider := providerFromEnvOr("AI_EMBEDDING_PROVIDER", textProvider)
	audioProvider := providerFromEnvOr("AI_AUDIO_PROVIDER", textProvider)

	// テキストは継承元が無い（fallbackProvider を空にして継承を発生させない）。
	// local なら base URL が必須、openai なら本家が既定になる。
	textBaseURL, textExplicit, err := resolveBaseURL(
		textProvider, "AI_TEXT_BASE_URL", "", defaultOpenAIBaseURL, false)
	if err != nil {
		return nil, err
	}
	// 埋め込み・音声の base URL 未設定時はテキストと同じ推論先を使う（1台に全部載せる構成が多いため）。
	// provider も継承されるため、テキストを local にすれば埋め込み・音声も
	// 同じローカル推論先・ダミーキーになる。別の推論先に分けたい場合だけ個別に指定する。
	embeddingBaseURL, embeddingExplicit, err := resolveBaseURL(
		embeddingProvider, "AI_EMBEDDING_BASE_URL", textProvider, textBaseURL, textExplicit)
	if err != nil {
		return nil, err
	}
	audioBaseURL, audioExplicit, err := resolveBaseURL(
		audioProvider, "AI_AUDIO_BASE_URL", textProvider, textBaseURL, textExplicit)
	if err != nil {
		return nil, err
	}

	key := firstNonEmpty(os.Getenv("OPENAI_API_KEY"))
	model := firstNonEmpty(optionalModel, os.Getenv("AI_TEXT_MODEL"), os.Getenv("OPENAI_MODEL"), "gpt-4o-mini")
	embeddingModel := firstNonEmpty(
		os.Getenv("AI_EMBEDDING_MODEL"), os.Getenv("OPENAI_EMBEDDING_MODEL"), "text-embedding-3-small")

	cli := &Client{
		DefaultModel:       model,
		EmbeddingModel:     embeddingModel,
		apiKey:             key,
		textKey:            keyFor(textProvider, textBaseURL, textExplicit, key),
		embeddingKey:       keyFor(embeddingProvider, embeddingBaseURL, embeddingExplicit, key),
		audioKey:           keyFor(audioProvider, audioBaseURL, audioExplicit, key),
		baseURL:            textBaseURL,
		embeddingBaseURL:   embeddingBaseURL,
		audioBaseURL:       audioBaseURL,
		textProvider:       textProvider,
		embeddingProvider:  embeddingProvider,
		audioProvider:      audioProvider,
		textAvailable:      textProvider == providerLocal || key != "",
		embeddingAvailable: embeddingProvider == providerLocal || key != "",
		audioAvailable:     audioProvider == providerLocal || key != "",
	}

	cli.c = newSDKClient(cli.textKey, textBaseURL)
	if embeddingBaseURL == textBaseURL && embeddingProvider == textProvider {
		cli.embedC = cli.c
	} else {
		cli.embedC = newSDKClient(cli.embeddingKey, embeddingBaseURL)
	}

	cli.setupFallbacks(key)

	if !cli.textAvailable || !cli.embeddingAvailable || !cli.audioAvailable {
		slog.Warn("AI provider is degraded: OPENAI_API_KEY が未設定のため一部のAI機能が利用できません",
			"text", cli.textProvider, "text_available", cli.textAvailable,
			"embedding", cli.embeddingProvider, "embedding_available", cli.embeddingAvailable,
			"audio", cli.audioProvider, "audio_available", cli.audioAvailable)
	}
	return cli, nil
}

// keyFor は系統ごとに送る API キーを返す。
//
// 実キーを渡すのは「provider が openai」かつ「OpenAI 本家宛、または base URL が
// env で明示指定されている（= プロキシ・互換ゲートウェイを operator が意図して指定した）」場合だけ。
//
//   - provider=local: 常にダミー。「OPENAI_API_KEY を残したまま provider を local に
//     切り替える」という最も自然な移行手順で実キーが外部へ出るのを防ぐ
//   - 継承した base URL: 明示指定ではないのでダミー（テキストのローカル推論先を
//     埋め込み・音声が継承したケース）
func keyFor(provider, baseURL string, explicit bool, key string) string {
	if provider != providerOpenAI {
		return localPlaceholderAPIKey
	}
	if isOpenAIEndpoint(baseURL) {
		return key
	}
	// 明示指定のゲートウェイでも、平文で外部ホストへ実キーを送るのは許さない。
	// AI_TEXT_PROVIDER=openai のまま base URL をローカル推論先に向けた設定ミスで
	// 実キーが出るのを防ぐ（#1293 レビュー）。
	if explicit && allowsRealKey(baseURL) {
		return key
	}
	return localPlaceholderAPIKey
}

// allowsRealKey は「その URL に実 API キーを送ってよいか」を判定する。
//
// https なら宛先を問わず可。平文 http はループバック宛だけ許す
// （ローカルの互換ゲートウェイ経由は実運用であり、鍵がネットワークに出ない）。
// フォールバック先 URL の検証（validatedFallbackBaseURL）も同じ判定を使う。
// 同じ「平文だが安全か」を2箇所で別々に判断すると必ず食い違うため。
func allowsRealKey(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Scheme, "https") {
		return true
	}
	return strings.EqualFold(u.Scheme, "http") && isLoopbackHost(u.Hostname())
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// isOpenAIEndpoint は base URL が OpenAI 本家（https）かを判定する。
// scheme も見るのは、http:// の typo で実キーが平文送信されるのを防ぐため。
func isOpenAIEndpoint(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	if strings.ToLower(u.Scheme) != "https" {
		return false
	}
	return strings.ToLower(u.Hostname()) == "api.openai.com"
}

// providerFromEnvOr は env 未設定時に fallbackProvider を返す providerFromEnv。
func providerFromEnvOr(key, fallbackProvider string) string {
	if strings.TrimSpace(os.Getenv(key)) == "" {
		return fallbackProvider
	}
	return providerFromEnv(key)
}

func newSDKClient(key, baseURL string) *openai.Client {
	config := openai.DefaultConfig(key)
	config.BaseURL = baseURL
	return openai.NewClientWithConfig(config)
}

// newSDKClientWithTransport は独自トランスポート（フォールバック用）を通す SDK クライアントを返す。
func newSDKClientWithTransport(key, baseURL string, transport http.RoundTripper) *openai.Client {
	config := openai.DefaultConfig(key)
	config.BaseURL = baseURL
	config.HTTPClient = &http.Client{Transport: transport}
	return openai.NewClientWithConfig(config)
}

// NewWithBaseURL はテスト用コンストラクタ。baseURL を差し替えてモックサーバーを利用できる。
func NewWithBaseURL(baseURL, model string) *Client {
	cli := &Client{
		DefaultModel:       model,
		EmbeddingModel:     "text-embedding-3-small",
		apiKey:             "test-key",
		textKey:            "test-key",
		embeddingKey:       "test-key",
		audioKey:           "test-key",
		baseURL:            baseURL,
		embeddingBaseURL:   baseURL,
		audioBaseURL:       baseURL,
		textProvider:       providerOpenAI,
		embeddingProvider:  providerOpenAI,
		audioProvider:      providerOpenAI,
		textAvailable:      true,
		embeddingAvailable: true,
		audioAvailable:     true,
	}
	cli.c = newSDKClient("test-key", baseURL)
	cli.embedC = cli.c
	return cli
}

// BaseURL はテキスト生成の base URL を返す。
func (cli *Client) BaseURL() string {
	if cli.baseURL != "" {
		return cli.baseURL
	}
	return defaultOpenAIBaseURL
}

// EmbeddingBaseURL は埋め込みの base URL を返す。
func (cli *Client) EmbeddingBaseURL() string {
	if cli.embeddingBaseURL != "" {
		return cli.embeddingBaseURL
	}
	return cli.BaseURL()
}

// AudioBaseURL は音声(STT/TTS)の base URL を返す。
func (cli *Client) AudioBaseURL() string {
	if cli.audioBaseURL != "" {
		return cli.audioBaseURL
	}
	return cli.BaseURL()
}

// Providers は系統ごとのプロバイダ名を返す（起動ログ・管理画面用）。
func (cli *Client) Providers() (text, embedding, audio string) {
	if cli == nil {
		return "", "", ""
	}
	return cli.textProvider, cli.embeddingProvider, cli.audioProvider
}

// Degraded は縮退している系統があるかを返す。
func (cli *Client) Degraded() bool {
	if cli == nil {
		return true
	}
	return !cli.textAvailable || !cli.embeddingAvailable || !cli.audioAvailable
}

// ensureText / ensureEmbedding / ensureAudio は各系統が呼び出せる状態かを確認する。
// nil クライアント・SDK未初期化も同じエラーに寄せて、呼び出し側が縮退を1種類のエラーで扱えるようにする。
func (cli *Client) ensureText() error {
	if cli == nil || cli.c == nil || !cli.textAvailable {
		return ErrAIUnavailable
	}
	return nil
}

func (cli *Client) ensureEmbedding() error {
	if cli == nil || cli.embedC == nil || !cli.embeddingAvailable {
		return ErrAIUnavailable
	}
	return nil
}

func (cli *Client) ensureAudio() error {
	if cli == nil || !cli.audioAvailable {
		return ErrAIUnavailable
	}
	return nil
}

// ensureRealtime は Realtime API が呼べる状態かを確認する。
//
// Realtime は OpenAI 固有の API で OpenAI 互換サーバーには存在しないため、
// 音声系統をローカルへ向けている構成では縮退させる（ダミーキーを本家へ送っても 401 になる）。
// 実キーが必要なので apiKey を直接見る。
func (cli *Client) ensureRealtime() error {
	if cli == nil || cli.audioProvider != providerOpenAI || cli.apiKey == "" {
		return ErrAIUnavailable
	}
	return nil
}
