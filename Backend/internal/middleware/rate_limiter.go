package middleware

// レート制限ミドルウェア（Issue #325 / #617）
// 既定はインメモリ。REDIS_URL 利用時は UseRedisRateLimiters で全制限器を共有 Redis へ差し替える（SOCAIAGENT-822）。

import (
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"Backend/internal/safego"
)

// KeyRateLimiter はキー単位のレート制限インターフェース（#617）。
type KeyRateLimiter interface {
	Allow(key string) bool
}

// rateLimitEntry は1つのキーに対するリクエスト履歴を保持する
type rateLimitEntry struct {
	mu         sync.Mutex
	timestamps []time.Time
}

// RateLimiter はスライディングウィンドウ方式のインメモリレート制限器
type RateLimiter struct {
	entries sync.Map
	window  time.Duration
	maxReqs int
}

// NewRateLimiter は新しいインメモリ RateLimiter を生成する
func NewRateLimiter(window time.Duration, maxReqs int) *RateLimiter {
	rl := &RateLimiter{window: window, maxReqs: maxReqs}
	// 掃除ループが panic するとプロセスごと落ちる。safego 経由にする(#1446)。
	safego.Go(rl.cleanupLoop)
	return rl
}

// Allow はキーに対して1リクエストを記録し、制限内なら true を返す
func (rl *RateLimiter) Allow(key string) bool {
	val, _ := rl.entries.LoadOrStore(key, &rateLimitEntry{})
	entry := val.(*rateLimitEntry)

	entry.mu.Lock()
	defer entry.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	valid := entry.timestamps[:0]
	for _, t := range entry.timestamps {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}
	entry.timestamps = valid

	if len(entry.timestamps) >= rl.maxReqs {
		return false
	}
	entry.timestamps = append(entry.timestamps, now)
	return true
}

func (rl *RateLimiter) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-rl.window)
		rl.entries.Range(func(k, v any) bool {
			entry := v.(*rateLimitEntry)
			entry.mu.Lock()
			valid := entry.timestamps[:0]
			for _, t := range entry.timestamps {
				if t.After(cutoff) {
					valid = append(valid, t)
				}
			}
			entry.timestamps = valid
			empty := len(entry.timestamps) == 0
			entry.mu.Unlock()
			if empty {
				rl.entries.Delete(k)
			}
			return true
		})
	}
}

// ClientIPHeader は BFF(Next.js Route Handler)が実クライアントIPを載せるヘッダー名 (#1407)。
const ClientIPHeader = "X-Client-IP"

// InternalTokenHeader は内部サービス間の共有シークレットを載せるヘッダー名。
// Backend -> RAG で既に使っている名前に揃える(Sentry のヘッダー除去対象にも入っている)。
const InternalTokenHeader = "X-Internal-Token"

// BFFInternalTokenEnv は BFF からの呼び出しであることを示す共有シークレットの環境変数名。
// frontend タスクと backend タスクへ同じ値を配る。
const BFFInternalTokenEnv = "BFF_INTERNAL_TOKEN"

// trustedForwardedClientIP は BFF が転送した実クライアントIPを返す。信用できない場合は空文字列。
//
// 信頼境界:
// backend の ALB はインターネットに直結しているため、X-Client-IP は誰でも送れる。
// 無条件に採用するとIP単位のレート制限を詐称で回避できるので、BFF と共有する
// BFF_INTERNAL_TOKEN が一致したときに限り採用する。未設定・不一致・IPとして不正な値は
// すべて無視し、呼び出し元は従来どおり ALB が付けた XFF 末尾へフォールバックする
// (シークレット未配布でもサービスが止まらないようにするため、拒否ではなく無視)。
func trustedForwardedClientIP(r *http.Request) string {
	expected := strings.TrimSpace(os.Getenv(BFFInternalTokenEnv))
	if expected == "" {
		return ""
	}
	provided := strings.TrimSpace(r.Header.Get(InternalTokenHeader))
	// 比較時間から推測されないよう定数時間比較（他の内部認証と同じ方針）
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		return ""
	}
	// BFF は1件しか載せない想定だが、経路が増えても XFF と同じ「末尾が実IP」の
	// 規則で読めるようにしておく。
	parts := strings.Split(r.Header.Get(ClientIPHeader), ",")
	ip := stripPort(strings.TrimSpace(parts[len(parts)-1]))
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

// GetClientIP は X-Forwarded-For / X-Real-IP を優先してクライアントIPを取得する。
//
// X-Forwarded-For はクライアントが自由に詐称でき、ALB は「既存の値の末尾」へ実IPを追記する。
// したがって信頼できるのは最後の要素のみ。以前は複数要素のときにカンマ区切り文字列を
// そのまま返しており、攻撃者が先頭を書き換えるだけで無限に異なるキーを作れたため、
// IP単位のレート制限(ログイン試行を含む)を完全に回避できた。
//
// BFF 経由のリクエストは XFF 末尾が frontend タスクの出口IP1つに収束し、IP単位の制限が
// 全利用者共通の上限として効いてしまう(#1407)。そのため信頼できる経路から届いた
// X-Client-IP のみを最優先で採用する。
func GetClientIP(r *http.Request) string {
	if ip := trustedForwardedClientIP(r); ip != "" {
		return ip
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
			return stripPort(last)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return stripPort(xri)
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// stripPort は "IP:port" 形式ならホスト部を返す。XFF の要素は通常IPのみだが、
// ポート付きで送出する実装もあるため正規化してキーの重複を防ぐ。
func stripPort(v string) string {
	if host, _, err := net.SplitHostPort(v); err == nil {
		return host
	}
	return v
}

// LoginRateLimiter はログイン試行のレート制限器（差し替え可能）
// IP単位: 1分間に20回まで
// 学生・管理者のログインと、企業ポータルのログイン・トークンを受け取る API（登録・招待の受諾・パスワード再設定）が使う。
var LoginRateLimiter KeyRateLimiter = NewRateLimiter(time.Minute, 20)

// AuthTokenRateLimiter は学生側の、トークンを受け取る認証不要の API（登録の確認・登録・パスワード再設定・
// メールアドレスの確認）の IP 単位の制限器（SOCAIAGENT-991）。値はログインと同じ（1分間に20回まで）。
// ログインとは別に数える。同じ制限器だと、無効なトークンの連打でログインまで 429 になる。
var AuthTokenRateLimiter KeyRateLimiter = NewRateLimiter(time.Minute, 20)

// PasswordResetRateLimiter はパスワードリセット要求のレート制限器（差し替え可能）
// IP単位: 1時間に5回まで
var PasswordResetRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, 5)

// VerificationResendRateLimiter は認証メール再送のIP単位の制限器。
// 未認証で叩けるうえ、メールが出るので、連打でメール爆撃の踏み台にされないための上限。
// 上限は環境変数で調整できる(正規利用の大半が BFF 経由で、IP が収束する場合を考慮)。
var VerificationResendRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("VERIFICATION_RESEND_RATE_LIMIT_PER_IP", 10))

// VerificationResendEmailRateLimiter は認証メール再送の、メールアドレス単位の制限器。
// 同じ人のメールボックスに、短時間に何通も送らないための上限(サービス層が使う)。
var VerificationResendEmailRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("VERIFICATION_RESEND_RATE_LIMIT_PER_EMAIL", 3))

// GuestCreateRateLimiter はゲスト作成（POST /api/auth/guest）の IP 単位の制限器 (SOCAIAGENT-689)。
// 未認証でユーザー行とトークンを作れるので、連打で行を積み上げられないための上限。
// 学校の共有 IP・BFF 経由で IP が収束するため緩めに取り、環境変数で調整できるようにする。
var GuestCreateRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("GUEST_CREATE_RATE_LIMIT_PER_IP", 20))

// RegistrationRequestRateLimiter / RegistrationRequestEmailRateLimiter は登録申請(確認メール送信)の制限器。
// 認証メール再送と同じ値・同じ環境変数で調整する。回数は再送とは別に数える。
var RegistrationRequestRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("VERIFICATION_RESEND_RATE_LIMIT_PER_IP", 10))
var RegistrationRequestEmailRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("VERIFICATION_RESEND_RATE_LIMIT_PER_EMAIL", 3))

// ConfigureRateLimiters は外部 KeyRateLimiter でグローバル制限器を差し替える（#617）。
func ConfigureRateLimiters(login, passwordReset KeyRateLimiter) {
	if login != nil {
		LoginRateLimiter = login
	}
	if passwordReset != nil {
		PasswordResetRateLimiter = passwordReset
	}
}

// GuestAIRateLimiter は未認証で叩けるAI呼び出し（ES添削・企業WEB検索）のIP単位制限（#1154）。
// 単一送信元からの連打を止めるためのもので、利用者ごとの公平な配分ではない。
// 正規利用の大半は Next.js の BFF 経由（BACKEND_URL=https://api.shukatsu-ai.jp）で届くため
// ALB から見た送信元は frontend タスクの出口IP1つに収束する。展示会会場のNATでも同様。
// したがってIP単位は緩く取り、課金の総量は下の全体上限で止める。
var GuestAIRateLimiter KeyRateLimiter = NewRateLimiter(10*time.Minute, envPositiveInt("GUEST_AI_RATE_LIMIT_PER_IP", 300))

// AuthenticatedAIRateLimiter は認証済み利用者の AI 呼び出しを毎分で止める（SOCAIAGENT-529）。
// 日次予算とは別。漏れたトークンで毎秒叩かれると、予算の集計が追いつく前に費用が積み上がる。
// 面接の発話は数秒に1回なので、60回/分なら会話は通り、スクリプトの連打は止まる。
var AuthenticatedAIRateLimiter KeyRateLimiter = NewRateLimiter(time.Minute, envPositiveInt("AUTHED_AI_RATE_LIMIT_PER_MINUTE", 60))

// GuestAIGlobalRateLimiter は同エンドポイント群の全体上限（#1154）。
// IPを変えれば per-IP 制限は回避できるため、実質的なコスト上限はこちらが担う。
var GuestAIGlobalRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("GUEST_AI_RATE_LIMIT_GLOBAL", 1000))

// CorrelationMapRateLimiter は企業相関図（未認証で叩ける）のIP単位制限（SOCAIAGENT-694）。
// GuestAIRateLimiter と同じく、BFF 経由で送信元IPが収束しうるため緩めに取り、環境変数で調整できるようにする。
var CorrelationMapRateLimiter KeyRateLimiter = NewRateLimiter(10*time.Minute, envPositiveInt("CORRELATION_MAP_RATE_LIMIT_PER_IP", 300))

// envPositiveInt は環境変数を正の整数として読む。未設定・不正値は既定値。
// 展示会中に上限へ当たった場合、再ビルドせずタスク定義の環境変数だけで緩められるようにするための調整つまみ。
func envPositiveInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

// IntegrationRateLimiter は学校向け外部 API の流量制限（SOCAIAGENT-857）。
// キーはクライアントごと（API 呼び出し）と、トークン発行の client_id・IP ごと。
var IntegrationRateLimiter KeyRateLimiter = NewRateLimiter(time.Minute, envPositiveInt("INTEGRATION_RATE_LIMIT_PER_MINUTE", 60))

// CompanyEntryRateLimiter は企業情報ゲスト投稿のレート制限器（#754）
// IP単位: 1時間に5回まで
var CompanyEntryRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, 5)

// ContactRateLimiter はお問い合わせフォーム（未ログインで送れる）の IP 単位の制限器（SOCAIAGENT-895）。
// 送るたびに運営へメールが飛ぶので、連打で通知を溢れさせないための上限。
var ContactRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("CONTACT_RATE_LIMIT_PER_IP", 10))

// ContactGlobalRateLimiter はお問い合わせ全体の上限（SOCAIAGENT-895。GuestAIGlobalRateLimiter と同じ形）。
// IP を変えながら送られても DB と運営への通知が溢れないよう、超えた分は 429 で断る。キーは "global" 固定。
var ContactGlobalRateLimiter KeyRateLimiter = NewRateLimiter(time.Hour, envPositiveInt("CONTACT_RATE_LIMIT_GLOBAL", 100))

// LoginRateLimit はログインエンドポイントのレート制限ミドルウェア
func LoginRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := GetClientIP(r)
		if !LoginRateLimiter.Allow(ip) {
			http.Error(w, "Too Many Requests: お試し回数の上限に達しました。しばらく待ってから再試行してください。", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

// PasswordResetRateLimit はパスワードリセットエンドポイントのレート制限ミドルウェア
func PasswordResetRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := GetClientIP(r)
		if !PasswordResetRateLimiter.Allow(ip) {
			http.Error(w, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}
