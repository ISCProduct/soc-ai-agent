package routes

import (
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/auth"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"
	"Backend/internal/usagectx"
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// OrganizationIDResolver は認証済みユーザーの組織IDを解決する。
type OrganizationIDResolver interface {
	ResolveOrganizationID(userID uint) (uint, error)
	IsUserAdmin(userID uint) (bool, error)
}

// EchoUserAuth はX-User-Token JWTを検証するEcho nativeミドルウェアを返す。
// userSecret が未設定の場合はフェイルクローズ（503）として動作する。
// access が非 nil の場合、退会済みユーザーを遮断する。
// orgs が非 nil の場合、organization_id をリクエストコンテキストへ載せる。
func EchoUserAuth(userSecret string, access auth.UserAccessGuard, orgs ...OrganizationIDResolver) echo.MiddlewareFunc {
	var resolver OrganizationIDResolver
	if len(orgs) > 0 {
		resolver = orgs[0]
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if userSecret == "" {
				return echo.NewHTTPError(http.StatusServiceUnavailable, "Service Unavailable: authentication not configured")
			}
			token := c.Request().Header.Get("X-User-Token")
			if token == "" {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			userID, _, issuedAt, err := middleware.ParseJWTWithIssuedAt(token, userSecret)
			if err != nil {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			if access != nil {
				if err := access.EnsureActiveUser(userID); err != nil {
					if errors.Is(err, auth.ErrAccountWithdrawn) {
						return echo.NewHTTPError(http.StatusForbidden, "account has been withdrawn")
					}
					return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
				}
				if err := access.EnsureUserJWTNotRevoked(userID, issuedAt); err != nil {
					if errors.Is(err, auth.ErrAccountWithdrawn) {
						return echo.NewHTTPError(http.StatusForbidden, "account has been withdrawn")
					}
					return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
				}
			}
			ctx := context.WithValue(c.Request().Context(), middleware.UserIDContextKey, userID)
			if resolver != nil {
				orgID, err := resolver.ResolveOrganizationID(userID)
				if err != nil {
					if errors.Is(err, organization.ErrOrganizationDisabled) {
						return echo.NewHTTPError(http.StatusForbidden, "organization is disabled")
					}
					return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve organization")
				}
				if orgID == 0 {
					return echo.NewHTTPError(http.StatusForbidden, "organization not found")
				}
				ctx = context.WithValue(ctx, middleware.OrganizationIDContextKey, orgID)
				if tenantOrgID, ok := middleware.TenantOrganizationIDFromContext(ctx); ok && tenantOrgID != orgID {
					isAdmin, err := resolver.IsUserAdmin(userID)
					if err != nil {
						return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve admin status")
					}
					if !isAdmin {
						return echo.NewHTTPError(http.StatusForbidden, "tenant mismatch")
					}
					// プラットフォーム管理者は自身の所属組織に関わらずアクセス先の学園として扱う
					ctx = context.WithValue(ctx, middleware.OrganizationIDContextKey, tenantOrgID)
				}
			}
			// AI利用量の配賦先をここで一度だけ載せる（#1294）。
			// 各サービスが個別にユーザー/組織を引き回さなくても、この経路の
			// AI 呼び出しはすべて機能別・組織別に配賦できる。
			orgID, _ := middleware.OrganizationIDFromContext(ctx)
			ctx = usagectx.WithActor(ctx, userID, orgID)
			c.SetRequest(c.Request().WithContext(ctx))
			if err := requireTermsConsent(c, models.TermsSubjectUser, userID); err != nil {
				return err
			}
			return next(c)
		}
	}
}

// EchoOptionalUserAuth は X-User-Token があれば実行者を載せ、無ければ素通りする（#1531）。
//
// ES添削は未ログインでも使える経路として開いている（認証を必須にすると、
// ログイン前に試してもらう導線が壊れる）。一方で結果を履歴として残すには
// 実行者が要る。そこで「あれば使う、無ければ従来どおり」にする。
//
// 壊れたトークン・退会済みユーザーは 401 ではなく「未ログイン」として扱う。
// ここで弾くと、トークンの期限が切れただけで添削そのものが使えなくなる。
// 本人として保存されないだけで、機能は従来どおり動く方を選ぶ。
//
// 必須認証が要る経路には使わないこと。EchoUserAuth と違って素通りする。
func EchoOptionalUserAuth(userSecret string, access auth.UserAccessGuard, orgs ...OrganizationIDResolver) echo.MiddlewareFunc {
	var resolver OrganizationIDResolver
	if len(orgs) > 0 {
		resolver = orgs[0]
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			token := c.Request().Header.Get("X-User-Token")
			if userSecret == "" || token == "" {
				return next(c)
			}
			userID, _, issuedAt, err := middleware.ParseJWTWithIssuedAt(token, userSecret)
			// userID == 0 も弾く。ParseJWT は失敗時に 0 を返す約束だが、
			// その内部規約に依存せずここで閉じる（依存すると、約束が変わったときに
			// 誰のものか分からない実行者が載る）。
			if err != nil || userID == 0 {
				return next(c)
			}
			if access != nil {
				if err := access.EnsureActiveUser(userID); err != nil {
					return next(c)
				}
				if err := access.EnsureUserJWTNotRevoked(userID, issuedAt); err != nil {
					return next(c)
				}
			}
			var orgID uint
			if resolver != nil {
				resolved, err := resolver.ResolveOrganizationID(userID)
				if err != nil || resolved == 0 {
					// 組織が確定しない実行者は載せない。載せると、呼び出し側が
					// 「本人は分かったが所属は分からない」状態で保存先を決めることになり、
					// 既定組織へ倒すなどして別学園の行として永続化されうる（#1531）。
					// 無効化された組織・一時的な DB 障害もここに入る。
					return next(c)
				}
				orgID = resolved
			}
			ctx := context.WithValue(c.Request().Context(), middleware.UserIDContextKey, userID)
			if orgID > 0 {
				ctx = context.WithValue(ctx, middleware.OrganizationIDContextKey, orgID)
				// テナントを跨いだアクセスは本人の所属として扱わない。
				// 他学園のサブドメインから送られた添削が本人の学園の履歴に混ざると、
				// 帰属が追えなくなる（EchoUserAuth は同じ状況を 403 にしている）。
				if tenantOrgID, ok := middleware.TenantOrganizationIDFromContext(ctx); ok && tenantOrgID != orgID {
					return next(c)
				}
			}
			// AI利用量の配賦先も載せる（#1294）。未ログインのときは従来どおり NULL のまま。
			ctx = usagectx.WithActor(ctx, userID, orgID)
			c.SetRequest(c.Request().WithContext(ctx))
			if err := requireTermsConsent(c, models.TermsSubjectUser, userID); err != nil {
				return err
			}
			return next(c)
		}
	}
}

// EchoTenantResolver は X-Tenant-Slug ヘッダー(学園サブドメインラベル)から組織を解決し、
// リクエストコンテキストへ載せるEcho nativeミドルウェア。
// ヘッダー未指定の場合は何もしない（テナント概念のないアクセスとの後方互換のため）。
func EchoTenantResolver(orgs *organization.OrganizationService) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			slug := c.Request().Header.Get("X-Tenant-Slug")
			if slug == "" {
				return next(c)
			}
			org, err := orgs.ResolveBySlug(slug)
			if err != nil {
				return echo.NewHTTPError(http.StatusForbidden, "unknown tenant")
			}
			ctx := context.WithValue(c.Request().Context(), middleware.TenantOrganizationIDContextKey, org.ID)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// EchoAdminAuth はX-Admin-Email / X-Admin-Tokenヘッダーを検証するEcho nativeミドルウェアを返す。
// 検証済み管理者のユーザーIDを AdminUserIDContextKey へ格納する(後続のEchoAdminSchoolScope等が利用する)。
// EchoStaticSecretAuth はログインユーザーを介さないサービス間呼び出し（CI等）向けの
// 単純な共有シークレット認証。X-Admin-Secretヘッダーの値をserviceSecretと定数時間比較する。
//
// ここで使うのは SERVICE_SECRET であって ADMIN_SECRET ではない(#1158)。
// ADMIN_SECRET は管理者/職員トークンのHMAC鍵で、漏れると /api/admin/* の全権限が取れる。
// CIは既知の値でこのエンドポイントを叩く必要があるため、両者を同じ値にすると
// HMAC鍵の露出面がCIまで広がる。未設定時は503でfail-closeし、ADMIN_SECRETへは
// フォールバックしない（フォールバックすると分離した意味が無くなる）。
func EchoStaticSecretAuth(serviceSecret string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if serviceSecret == "" {
				// 設定不備の503であることを本文のコードで名乗る。
				// api.* は ALB 直結(infra/terraform/environments/prod/main.tf の
				// aws_route53_record.backend)なので、ALB が healthy target ゼロで返す503も
				// 同じ 503 として CI に見える。CI はこのコードの有無で
				// 「設定不備(放置しても直らない)」と「停止中(次回で回収される)」を分ける。
				return echo.NewHTTPError(http.StatusServiceUnavailable, middleware.APIError{
					Code: "SERVICE_SECRET_NOT_CONFIGURED",
					Msg:  "Service Unavailable: service authentication not configured",
				})
			}
			token := c.Request().Header.Get("X-Admin-Secret")
			if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(serviceSecret)) != 1 {
				return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
			}
			return next(c)
		}
	}
}

func EchoAdminAuth(userRepo *repositories.UserRepository, adminSecret string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			email := c.Request().Header.Get("X-Admin-Email")
			if email == "" {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			user, err := userRepo.GetUserByEmail(email)
			// 管理者（is_admin）に加えて職員（role=staff）も管理エリアに入れる。
			// 職員は後段の schoolScope で担当校に絞られ、プラットフォーム系ルートは
			// EchoRequirePlatformAdmin / EchoRequireAdmin で弾かれる。
			if err != nil || user == nil || !user.CanAccessAdminArea() {
				return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
			}
			// ADMIN_SECRET 未設定の場合はフェイルクローズ（セキュリティ設定漏れを防ぐ）
			if adminSecret == "" {
				return echo.NewHTTPError(http.StatusServiceUnavailable, "Service Unavailable: admin authentication not configured")
			}
			token := c.Request().Header.Get("X-Admin-Token")
			// 署名・有効期限・管理者1名単位の失効(admin_token_not_before)を検証する(#1155)
			switch err := middleware.ValidateAdminTokenForUser(token, user, adminSecret); {
			case errors.Is(err, middleware.ErrAdminTokenExpired):
				return echo.NewHTTPError(http.StatusForbidden, "管理者トークンの有効期限が切れました。再ログインしてください。")
			case err != nil:
				return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
			}
			ctx := context.WithValue(c.Request().Context(), middleware.AdminUserIDContextKey, user.ID)
			// is_admin かどうかを積む。職員（staff かつ is_admin=false）と区別し、
			// 「無制限＝全校」やプラットフォーム系の判定に使う。
			ctx = context.WithValue(ctx, middleware.AdminIsPlatformContextKey, user.IsAdmin)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// EchoAdminSchoolScope は管理者(先生)の担当校にもとづき、クエリパラメータ school_id を検証し
// AdminSchoolFilterContextKey へ絞り込み対象(nilは絞り込みなし)を格納するEcho nativeミドルウェア。
// EchoAdminAuth より後段に配置すること(AdminUserIDContextKeyに依存する)。
func EchoAdminSchoolScope(schools *school.SchoolService) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			adminUserID, ok := middleware.AdminUserIDFromContext(c.Request().Context())
			if !ok {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			isPlatform := middleware.AdminIsPlatformFromContext(c.Request().Context())
			restricted, allowedSchoolIDs, err := schools.ResolveAccess(isPlatform, adminUserID)
			if err != nil {
				return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve school access")
			}

			var schoolID *uint
			if raw := c.QueryParam("school_id"); raw != "" {
				id, err := strconv.ParseUint(raw, 10, 64)
				if err != nil {
					return echo.NewHTTPError(http.StatusBadRequest, "invalid school_id")
				}
				v := uint(id)
				schoolID = &v
			}

			if restricted {
				if schoolID == nil {
					return echo.NewHTTPError(http.StatusBadRequest, "school_id is required")
				}
				allowed := false
				for _, id := range allowedSchoolIDs {
					if id == *schoolID {
						allowed = true
						break
					}
				}
				if !allowed {
					return echo.NewHTTPError(http.StatusForbidden, "school access denied")
				}
			}

			ctx := context.WithValue(c.Request().Context(), middleware.AdminSchoolFilterContextKey, schoolID)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// EchoRequirePlatformAdmin は担当校を持つ管理者(教員・学園側)を拒否し、
// 担当校0件のシステム管理者だけを通す。EchoAdminAuth の後段に置くこと。
func EchoRequirePlatformAdmin(schools *school.SchoolService) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			adminUserID, ok := middleware.AdminUserIDFromContext(c.Request().Context())
			if !ok {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			// 職員（is_admin=false）は担当校0件でも「無制限」にはならないため、
			// is_admin を直接の条件にする。これが無いと職員ロール導入時に
			// 担当校0件の職員がプラットフォーム系ルートへ入れる穴になる。
			if !middleware.AdminIsPlatformFromContext(c.Request().Context()) {
				return echo.NewHTTPError(http.StatusForbidden, "platform admin only")
			}
			restricted, _, err := schools.ResolveAccess(true, adminUserID)
			if err != nil {
				return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve school access")
			}
			if restricted {
				return echo.NewHTTPError(http.StatusForbidden, "platform admin only")
			}
			return next(c)
		}
	}
}

// EchoRequireAdmin は is_admin を必須にする（職員=staff は不可）。
// 学校メンバー（教員）の割当など、権限管理に相当する操作に使う。
func EchoRequireAdmin() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !middleware.AdminIsPlatformFromContext(c.Request().Context()) {
				return echo.NewHTTPError(http.StatusForbidden, "この操作は管理者のみ行えます")
			}
			return next(c)
		}
	}
}

// echoGuestAIRateLimit は未認証で叩けるAI呼び出し（ES添削・企業WEB検索）の
// コスト濫用を止めるレート制限ミドルウェア（#1154）。
// 認証を付けられない仕様のため、IP単位＋全体上限の二段で課金の総量を抑える。
// REDIS_URL があれば制限器は共有Redisになる（middleware.UseRedisRateLimiters）。
func echoGuestAIRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.GuestAIRateLimiter.Allow(ip) || !middleware.GuestAIGlobalRateLimiter.Allow("global") {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoAuthenticatedAIRateLimit は認証済みの AI 呼び出しを利用者ごとに毎分で止める（SOCAIAGENT-529）。
// EchoUserAuth の後段に付ける。利用者 ID が無いリクエストは IP で数える。
func echoAuthenticatedAIRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			key := middleware.GetClientIP(c.Request())
			if userID, ok := middleware.UserIDFromContext(c.Request().Context()); ok {
				key = "user:" + strconv.FormatUint(uint64(userID), 10)
			}
			if !middleware.AuthenticatedAIRateLimiter.Allow(key) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// EchoMetricsAuth は /metrics を Bearer トークンで保護するミドルウェア（#1186）。
//
// backend の ALB はインターネットに直結しているため、無防備に開けるとエンドポイント一覧・
// リクエスト数・レイテンシ分布が誰でも読める。Prometheus の scrape_config は
// authorization.credentials で Bearer を送れるので、標準的な形で合わせる。
func EchoMetricsAuth(token string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// "Bearer " 無しの素のトークンは受け付けない。TrimPrefix だと素通りしてしまう。
			provided, ok := strings.CutPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
			// 比較時間から推測されないよう定数時間比較を使う（他の認証経路と同じ方針）。
			if !ok || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			return next(c)
		}
	}
}

// MetricsSkipper は /metrics の計装対象から外すリクエストを判定する（#1186）。
//
// ALB のヘルスチェックは30秒ごとに来るため、含めるとリクエスト数の大半を占めて
// 実際のトラフィックが読めなくなる。
//
// ルートに一致しないリクエスト(404)も外す。この場合 c.Path() が空になり、
// echoprometheus は url ラベルへ生のパスを入れる。ALB はインターネット直結で
// スキャンを日常的に受けるため、放置するとラベルの種類が無限に増え、プロセスと
// スクレイパのメモリを食いつぶす。404 の総数は ALB 側のメトリクスで見る。
func MetricsSkipper(c echo.Context) bool {
	switch c.Path() {
	case "", "/health", "/healthz", "/metrics":
		return true
	}
	return false
}

// BodyLimitSkipper はグローバルのボディサイズ上限から外すリクエストを判定する。
//
// 面接動画だけは maxVideoSize(500MB) を通す必要があり、ルート側で個別の上限を置いている。
// このスキッパーは e.Use（ルーティング前）で使うため c.Path() はまだ空で、生パスで見る。
func BodyLimitSkipper(c echo.Context) bool {
	return strings.HasSuffix(c.Request().URL.Path, "/upload-video")
}
