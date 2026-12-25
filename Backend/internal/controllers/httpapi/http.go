package httpapi

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/logger"
	"Backend/internal/middleware"
	"Backend/internal/openai"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
)

// ── エラーコード定数 ──────────────────────────────────────────────────────────

const (
	ErrCodeDuplicateEmail        = "DUPLICATE_EMAIL"
	ErrCodeNotFound              = "NOT_FOUND"
	ErrCodeValidationError       = "VALIDATION_ERROR"
	ErrCodeUnauthorized          = "UNAUTHORIZED"
	ErrCodeForbidden             = "FORBIDDEN"
	ErrCodeInvalidStatus         = "INVALID_STATUS"
	ErrCodeInternalError         = "INTERNAL_ERROR"
	ErrCodeServiceUnavail        = "SERVICE_UNAVAILABLE"
	ErrCodeConflict              = "CONFLICT"
	ErrCodeTooManyRequests       = "TOO_MANY_REQUESTS"
	ErrCodeInterviewCapacityFull = "INTERVIEW_CAPACITY_FULL"
	ErrCodeGatewayTimeout        = "GATEWAY_TIMEOUT"
	ErrCodeBadGateway            = "BAD_GATEWAY"
)

// ── ヘルパー関数 ──────────────────────────────────────────────────────────────

// NewAPIError はエラーコード付きの echo エラーを生成する。
// detail は省略可能（省略時はレスポンスに含まれない）。
func NewAPIError(status int, code, message string, detail ...string) error {
	d := ""
	if len(detail) > 0 {
		d = detail[0]
	}
	return echo.NewHTTPError(status, middleware.APIError{
		Code:   code,
		Msg:    message,
		Detail: d,
	})
}

// NewAPIErrorWithCause は NewAPIError に原因（cause）を付ける。原因は JSON の応答には出ず、
// Sentry へ送る Error() にだけ入るので、利用者に見せない内部の事情を調査用に残せる。
func NewAPIErrorWithCause(cause error, status int, code, message string) error {
	return NewAPIError(status, code, message).(*echo.HTTPError).SetInternal(cause)
}

// CapacityFullError は面接の同時数が上限のときの 429。待機の目安を Retry-After（秒）で返す。
// scope は満員になった枠の範囲（"global"=全体 / "organization"=学校単位）。detail に入れる。
func CapacityFullError(c echo.Context, scope string) error {
	const retryAfterSeconds = 60
	c.Response().Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	return NewAPIError(http.StatusTooManyRequests, ErrCodeInterviewCapacityFull,
		"現在、面接が混み合っていて開始できません。1〜2分ほど待ってから、もう一度お試しください。", scope)
}

// UintParam はパスパラメータを uint として取得する。
func UintParam(c echo.Context, key string) (uint, error) {
	s := c.Param(key)
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil || id == 0 {
		return 0, NewAPIError(http.StatusBadRequest, ErrCodeValidationError, "invalid "+key)
	}
	return uint(id), nil
}

const InternalServerErrorMessage = "内部エラーが発生しました"

// InternalError はエラーをログ出力しつつ echo.HTTPError を返す。
func InternalError(err error) error {
	LogError(err)
	// 504 にするのは LLM の打ち切りだけ。DB・S3・RAG などの deadline は従来どおり 500 にする(#1779)。
	if errors.Is(err, openai.ErrAICallTimeout) {
		return NewAPIError(http.StatusGatewayTimeout, ErrCodeGatewayTimeout,
			"処理に時間がかかっています。時間をおいて再度お試しください。")
	}
	// AI プロバイダ未設定・ローカル推論先の障害は設定/運用の問題で、リトライすれば
	// 回復しうる。500 + 「内部エラー」だと API 利用者が原因を切り分けられないため
	// 503 + 明示メッセージにする(#1293)。InternalError を通る全経路に一様に効かせる。
	if errors.Is(err, openai.ErrAIUnavailable) {
		return NewAPIError(http.StatusServiceUnavailable, ErrCodeServiceUnavail,
			"現在AI機能を利用できません。しばらくしてから再度お試しください。")
	}
	// 予算超過の英語センチネルを本文に出さない。429 なので待てばよいと分かる。
	if errors.Is(err, companyfetch.ErrSearchBudgetExceeded) {
		return NewAPIError(http.StatusTooManyRequests, ErrCodeTooManyRequests,
			"検索の回数が多すぎます。少し時間を置いてからお試しください。")
	}
	return NewAPIError(http.StatusInternalServerError, ErrCodeInternalError, InternalServerErrorMessage)
}

// NotFoundOrInternal は「対象が無い」ときだけ 404 を返し、それ以外（DB 障害など）は
// InternalError で 500 にする。DB の文言は本文に出さず、原因はログに残る（SOCAIAGENT-776）。
// notFoundMsg は 404 の本文（例: "company not found"）。
// repository.ErrNotFound は gorm.ErrRecordNotFound と同じ値なので、gorm のエラーを素通しで返す経路でも判定できる。
func NotFoundOrInternal(err error, notFoundMsg string) error {
	if errors.Is(err, repository.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, notFoundMsg)
	}
	return InternalError(err)
}

// UserID は echo.Context のリクエストコンテキストからユーザーIDを取得する。
func UserID(c echo.Context) (uint, bool) {
	userID, ok := c.Request().Context().Value(middleware.UserIDContextKey).(uint)
	return userID, ok && userID != 0
}

// CompanyUserID は企業ポータル認証済みユーザーIDを取得する。
func CompanyUserID(c echo.Context) (uint, bool) {
	companyUserID, ok := middleware.CompanyUserIDFromContext(c.Request().Context())
	return companyUserID, ok
}

// EnsureAdminSchoolAccess は、対象リソースの学校ID(未割当ならnil)に対して、
// 呼び出し元admin(担当校制限がある場合)がアクセスしてよいかを検証する共通ヘルパー
// (#980/#981/#982/#984で同一ロジックが3コントローラーに重複していたのを統合)。
// schoolsが未設定(呼び出し元でのDI漏れ)の場合はfail-closedで拒否する。
func EnsureAdminSchoolAccess(ctx echo.Context, schools *school.SchoolService, targetSchoolID *uint) error {
	if schools == nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	allowed, err := schools.CanAdminAccessSchool(isPlatform, adminUserID, targetSchoolID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve school access")
	}
	if !allowed {
		return echo.NewHTTPError(http.StatusForbidden, "school access denied")
	}
	return nil
}

// EnsureAdminSchoolAccessForUser は「対象ユーザー」に対する担当校スコープ検証（#1675）。
//
// users.school_id は本人の自己申告の学校名から解決されるため、素のまま
// EnsureAdminSchoolAccess に渡してはいけない。学校が本人の学園に属していなければ
// 未所属として扱い、担当校ありの管理者・職員には見せない（fail-close）。
// 対象ユーザーを読んでから認可を判定する経路は、必ずこちらを使うこと。
// 学校に属する行（卒業生就職情報の graduate_employments.school_id など）は
// 管理画面で直接指定される値で自己申告ではないため、EnsureAdminSchoolAccess のままでよい。
//
// 無制限の管理者は学校で絞らないため、学校の引き直しもしない（余分な問い合わせを避ける）。
func EnsureAdminSchoolAccessForUser(ctx echo.Context, schools *school.SchoolService, targetOrganizationID uint, targetSchoolID *uint) error {
	if schools == nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "school access check is not configured")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	allowed, err := schools.CanAdminAccessUser(isPlatform, adminUserID, targetOrganizationID, targetSchoolID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve school access")
	}
	if !allowed {
		return echo.NewHTTPError(http.StatusForbidden, "school access denied")
	}
	return nil
}

// AdminSchoolFilter は EchoAdminSchoolScope が設定した絞り込み対象(nilは絞り込みなし)を返す。
//
// ミドルウェア未適用のルートから呼ばれた場合は fail-closed で 500 を返す(#1157)。
// `schoolID, _ :=` で第2戻り値を捨てると、ルートから schoolScope が外れたときに
// 「絞り込みなし」と区別できず、全校のデータが返る fail-open になる。
func AdminSchoolFilter(ctx echo.Context) (*uint, error) {
	filter, ok := middleware.AdminSchoolFilterFromContext(ctx.Request().Context())
	if !ok {
		// 既存の teacher insight 経路と同じ 403 に揃える（#1027 の前例）。
		// ただし 403 だけでは「正当な権限拒否」と区別できず、ルート定義から
		// schoolScope が外れた設定ミスに気づけないのでログを残す(#1157)。
		LogError(fmt.Errorf("school scope middleware is missing: %s %s",
			ctx.Request().Method, ctx.Request().URL.Path))
		return nil, echo.NewHTTPError(http.StatusForbidden, "school scope is not resolved")
	}
	return filter, nil
}

// RequiredUintQuery は必須の正の整数クエリパラメータを返す。欠落・不正は 400。
func RequiredUintQuery(c echo.Context, key string) (uint, error) {
	raw := c.QueryParam(key)
	if raw == "" {
		return 0, echo.NewHTTPError(http.StatusBadRequest, key+" is required")
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, echo.NewHTTPError(http.StatusBadRequest, "invalid "+key)
	}
	return uint(id), nil
}

// IntQuery はクエリパラメータを整数として取得し、取得できない場合はデフォルト値を返す。
func IntQuery(c echo.Context, key string, def int) int {
	v := c.QueryParam(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// MaxNameQueryRunes は氏名検索の語の最大文字数。これを超えると 400。
const MaxNameQueryRunes = 100

// NameQuery は氏名検索のクエリを、前後の空白（全角含む）を除いて返す。未指定は空文字。
// 長い入力が LIKE の巨大なパターンになるのを防ぐため、MaxNameQueryRunes 文字を超えると 400 を返す。
func NameQuery(c echo.Context, key string) (string, error) {
	v := strings.TrimSpace(c.QueryParam(key))
	if len([]rune(v)) > MaxNameQueryRunes {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid "+key)
	}
	return v, nil
}

// MaxListLimit は一覧APIの1リクエストあたり取得件数の上限。
// admin の user/school/organization/company 系が 100 で頭打ちにしているのに揃える(#1412)。
const MaxListLimit = 100

// LimitQuery は一覧APIの limit クエリを取得し、MaxListLimit で頭打ちにする。
// 未指定・不正値・0以下は def を返す（def 自体も上限を超えない）。
//
// 上限が無いと limit=1000000 がそのままサービス/DBへ渡り、1リクエストで
// 全件が読まれてJSON化される(#1478)。同じ定数が各コントローラーに散らばると
// 追加したエンドポイントで付け忘れるため、ここに集約する。
func LimitQuery(c echo.Context, key string, def int) int {
	return min(IntQuery(c, key, def), MaxListLimit)
}

// MaxListPage は一覧APIの page クエリの上限。
// 10000 ページ × 最大 100 件で 100 万件。実データより十分大きい。
const MaxListPage = 10000

// PageQuery は一覧APIの page クエリ（1始まり）を取得する。
// 未指定・不正値・0以下は def を返す（IntQuery と同じ）。MaxListPage を超えたら 400。
//
// 上限が無いと page=9223372036854775807 で (page-1)*limit が int を溢れて負の offset になり、
// GORM が OFFSET を付けずに先頭ページを返す。溢れない巨大な値でも、巨大な OFFSET が DB に渡る（SOCAIAGENT-782）。
// 超えたときに上限へ丸めないのは、「空になるまで送る」連携が同じページを繰り返し受け取るため。
func PageQuery(c echo.Context, key string, def int) (int, error) {
	page := IntQuery(c, key, def)
	if page > MaxListPage {
		return 0, NewAPIError(http.StatusBadRequest, ErrCodeValidationError, "invalid "+key)
	}
	return page, nil
}

func LogError(err error) {
	if err == nil {
		return
	}
	file, line := "", 0
	if _, f, l, ok := runtime.Caller(2); ok {
		file, line = filepath.Base(f), l
		log.Printf("[ERROR] %s:%d %v", file, line, err)
	} else {
		log.Printf("[ERROR] %v", err)
	}
	logger.PutErrorJSON("internal", map[string]any{
		"error": err.Error(),
		"file":  file,
		"line":  line,
	})
}
