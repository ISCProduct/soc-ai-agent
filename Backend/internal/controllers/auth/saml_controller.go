package auth

import (
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/admin"
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/oauth"
	"Backend/internal/services/samlsso"

	"github.com/labstack/echo/v4"
)

// SAMLLoginer は検証済みの SAML の本人から、ログインするアカウントを決める。
type SAMLLoginer interface {
	LoginWithSAML(id samlsso.Identity, school *models.School) (*authsvc.AuthResponse, error)
}

// SAMLController は学校ごとの SAML ログイン（SOCAIAGENT-858）。
// ログイン後の流れ（短命コードで FE へ戻す）と、学園のサブドメインへの戻し方は OAuthController と共通。
type SAMLController struct {
	oauth   *OAuthController
	svc     *samlsso.Service
	login   SAMLLoginer
	audit   *admin.AuditLogService
	schools SchoolAccessResolver
}

// SchoolAccessResolver は管理者の担当校を返す（school.SchoolService.ResolveAccess）。
type SchoolAccessResolver interface {
	ResolveAccess(isAdmin bool, userID uint) (restricted bool, schoolIDs []uint, err error)
}

func NewSAMLController(oauthController *OAuthController, svc *samlsso.Service, login SAMLLoginer, audit *admin.AuditLogService) *SAMLController {
	return &SAMLController{oauth: oauthController, svc: svc, login: login, audit: audit}
}

// SetSchoolAccess は設定の画面・API を担当校に絞るために注入する。未注入なら設定は誰も触れない（fail-closed）。
func (c *SAMLController) SetSchoolAccess(r SchoolAccessResolver) {
	c.schools = r
}

// errSchoolAccessDenied は担当校でない学校の設定を触ろうとしたとき。
var errSchoolAccessDenied = errors.New("school access denied")

// configAccess は呼び出し元がこの学校の設定を触れるか確かめ、担当校に絞られた管理者（学校の管理者）かを返す。
// システム管理者（is_admin かつ担当校0件）は全校を触れる。職員はルートの EchoRequireAdmin で弾く。
func (c *SAMLController) configAccess(ctx echo.Context, schoolID uint) (restricted bool, err error) {
	if c.schools == nil {
		return false, errors.New("saml: school access resolver is not configured")
	}
	adminUserID, ok := middleware.AdminUserIDFromContext(ctx.Request().Context())
	if !ok {
		return false, errSchoolAccessDenied
	}
	isPlatform := middleware.AdminIsPlatformFromContext(ctx.Request().Context())
	restricted, ids, err := c.schools.ResolveAccess(isPlatform, adminUserID)
	if err != nil {
		return false, err
	}
	if restricted && !slices.Contains(ids, schoolID) {
		return true, errSchoolAccessDenied
	}
	return restricted, nil
}

func configAccessError(err error) error {
	if errors.Is(err, errSchoolAccessDenied) {
		return echo.NewHTTPError(http.StatusForbidden, "school access denied")
	}
	return httpapi.InternalError(err)
}

func schoolIDParam(ctx echo.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(ctx.Param(name), 10, 64)
	return uint(id), err == nil && id > 0
}

// loginErrorRedirect はログイン画面（/login）へ、理由のコードと問い合わせ番号（リクエスト ID）を付けて戻す。
// ログイン画面がコードを読んで理由を出す。
func loginErrorRedirect(ctx echo.Context, base, code string) error {
	q := url.Values{"error": {code}}
	if ref := ctx.Response().Header().Get(middleware.RequestIDHeader); ref != "" {
		q.Set("ref", ref)
	}
	return ctx.Redirect(http.StatusSeeOther, base+"/login?"+q.Encode())
}

// errorCode は失敗の理由を、ログイン画面で見せる種類に分ける。細かい理由はログにだけ出す。
func samlErrorCode(err error) string {
	switch {
	case errors.Is(err, samlsso.ErrNotConfigured), errors.Is(err, samlsso.ErrSchoolNotFound):
		return "saml_unavailable"
	case errors.Is(err, samlsso.ErrDomainNotAllowed), errors.Is(err, samlsso.ErrEmailMissing),
		errors.Is(err, oauth.ErrSAMLStaffNotRegistered), errors.Is(err, oauth.ErrSAMLAccountMismatch),
		errors.Is(err, oauth.ErrSAMLAccountWithdrawn):
		return "saml_no_account"
	}
	return "auth_failed"
}

// Login は学校の IdP のログイン画面へ送る。
// GET /api/auth/saml/:school_id/login?tenant=&bind=&test=1
func (c *SAMLController) Login(ctx echo.Context) error {
	tenant := ctx.QueryParam("tenant")
	base := c.oauth.tenantRedirectBase(tenant)
	schoolID, ok := schoolIDParam(ctx, "school_id")
	if !ok {
		return loginErrorRedirect(ctx, base, "saml_unavailable")
	}
	bind := ctx.QueryParam("bind")
	test := ctx.QueryParam("test") == "1"
	// ログイン後のコード交換で、始めたブラウザか確かめる値。テストログインはコードを出さないので要らない
	if bind == "" && !test {
		return loginErrorRedirect(ctx, base, "auth_failed")
	}
	redirect, err := c.svc.StartLogin(ctx.Request().Context(), samlsso.LoginRequest{
		SchoolID: schoolID, TenantSlug: tenant, Bind: bind, Test: test,
	})
	if err != nil {
		slog.Warn("[SAML] login start failed", "school_id", schoolID, "error", err)
		return loginErrorRedirect(ctx, base, samlErrorCode(err))
	}
	return ctx.Redirect(http.StatusSeeOther, redirect)
}

// ACS は IdP からの POST を受け、検証してログインさせる。テストログインなら受け取った属性を見せる。
// POST /api/auth/saml/:school_id/acs
func (c *SAMLController) ACS(ctx echo.Context) error {
	schoolID, ok := schoolIDParam(ctx, "school_id")
	if !ok {
		return loginErrorRedirect(ctx, c.oauth.tenantRedirectBase(""), "saml_unavailable")
	}
	res, err := c.svc.HandleACS(ctx.Request().Context(), ctx.Request(), schoolID)
	tenant, test := "", false
	if res != nil {
		tenant, test = res.Request.TenantSlug, res.Request.Test
	}
	base := c.oauth.tenantRedirectBase(tenant)
	if test && res != nil && res.School != nil {
		return c.renderTest(ctx, res, err)
	}
	if err != nil {
		slog.Warn("[SAML] acs rejected", "school_id", schoolID, "error", err)
		return loginErrorRedirect(ctx, base, samlErrorCode(err))
	}
	resp, err := c.login.LoginWithSAML(res.Identity, res.School)
	if err != nil {
		slog.Warn("[SAML] login rejected", "school_id", schoolID, "error", err)
		return loginErrorRedirect(ctx, base, samlErrorCode(err))
	}
	// コードを発行できなかったときも、理由を付けてログイン画面へ戻す（トップページへ戻すと理由が出ない）
	callback, err := c.oauth.issueCallbackURL(ctx, "saml", base, res.Request.Bind, resp)
	if err != nil {
		return loginErrorRedirect(ctx, base, "auth_failed")
	}
	return ctx.Redirect(http.StatusSeeOther, callback)
}

var samlTestTemplate = template.Must(template.New("saml-test").Parse(`<!doctype html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>テストログインの結果</title>
<style>body{font-family:"BIZ UDPGothic",sans-serif;max-width:760px;margin:32px auto;padding:0 16px;color:#0f172a;line-height:1.6}
table{border-collapse:collapse;width:100%}th,td{border:1px solid #d0d7de;padding:8px;text-align:left;vertical-align:top;word-break:break-all}
.ok{color:#007a5a}.ng{color:#8b0000}</style></head><body>
<h1>テストログインの結果：{{.School}}</h1>
{{if .Err}}<p class="ng"><strong>このままではログインできません。</strong>{{.Err}}</p>{{else}}<p class="ok"><strong>この設定でログインできます。</strong>アカウントは作っていません。</p>{{end}}
<h2>このシステムが読み取った値</h2>
<table><tr><th>メールアドレス</th><td>{{.Email}}</td></tr><tr><th>氏名</th><td>{{.Name}}</td></tr>
<tr><th>区分</th><td>{{.Affiliations}}（{{if .IsStaff}}教職員として扱う{{else}}学生として扱う{{end}}）</td></tr></table>
<h2>IdP から受け取った属性</h2>
<table><tr><th>名前</th><th>値</th></tr>{{range .Attrs}}<tr><td>{{.Name}}</td><td>{{.Values}}</td></tr>{{else}}<tr><td colspan="2">属性はありませんでした</td></tr>{{end}}</table>
<p>この画面を閉じて、管理画面に戻ってください。</p></body></html>`))

// renderTest はテストログインの結果を見せる。見せるのはログインした本人の属性だけ。
func (c *SAMLController) renderTest(ctx echo.Context, res *samlsso.ACSResult, err error) error {
	type attr struct {
		Name   string
		Values []string
	}
	var attrs []attr
	for name, vals := range res.Attributes {
		attrs = append(attrs, attr{name, vals})
	}
	sort.Slice(attrs, func(i, j int) bool { return attrs[i].Name < attrs[j].Name })
	msg := ""
	if err != nil {
		slog.Warn("[SAML] test login rejected", "school_id", res.School.ID, "error", err)
		switch {
		case errors.Is(err, samlsso.ErrEmailMissing):
			msg = "メールアドレスを読み取れませんでした。メールアドレスの属性の名前を確かめてください。"
		case errors.Is(err, samlsso.ErrDomainNotAllowed):
			msg = "メールアドレスのドメインが、ログインを許すドメインに入っていません。"
		default:
			msg = "IdP からの応答を確かめられませんでした。メタデータが最新か確かめてください。"
		}
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	ctx.Response().Header().Set("Content-Type", "text/html; charset=utf-8")
	ctx.Response().WriteHeader(http.StatusOK)
	return samlTestTemplate.Execute(ctx.Response(), map[string]any{
		"School": res.School.Name, "Err": msg, "Email": res.Identity.Email, "Name": res.Identity.Name,
		"Affiliations": res.Identity.Affiliations, "IsStaff": res.Identity.IsStaff, "Attrs": attrs,
	})
}

// Metadata は学校の SP メタデータ（XML）を返す。学校の情報システム担当が IdP に登録する。
// GET /api/auth/saml/:school_id/metadata
func (c *SAMLController) Metadata(ctx echo.Context) error {
	schoolID, ok := schoolIDParam(ctx, "school_id")
	if !ok {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	body, err := c.svc.Metadata(schoolID)
	if errors.Is(err, samlsso.ErrSchoolNotFound) {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.Blob(http.StatusOK, "application/samlmetadata+xml", body)
}

// samlLoginOption はログイン画面に出す、学校の SAML ログインの案内。
type samlLoginOption struct {
	SchoolID       uint   `json:"school_id"`
	IdPDisplayName string `json:"idp_display_name"`
}

// Lookup はメールアドレスのドメインから、SAML ログインを有効にしている学校を探す。
// GET /api/auth/saml/lookup?email=
func (c *SAMLController) Lookup(ctx echo.Context) error {
	cfg, err := c.svc.FindByEmail(ctx.Request().Context(), ctx.QueryParam("email"))
	if err != nil {
		return httpapi.InternalError(err)
	}
	if cfg == nil {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	return ctx.JSON(http.StatusOK, samlLoginOption{SchoolID: cfg.SchoolID, IdPDisplayName: cfg.IdPDisplayName})
}

// SchoolOption は学校の URL から来たとき、その学校で SAML ログインを使えるかを返す。
// GET /api/auth/saml/:school_id
func (c *SAMLController) SchoolOption(ctx echo.Context) error {
	schoolID, ok := schoolIDParam(ctx, "school_id")
	if !ok {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	cfg, err := c.svc.Config(ctx.Request().Context(), schoolID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if cfg == nil || cfg.Status != models.SAMLStatusEnabled {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	return ctx.JSON(http.StatusOK, samlLoginOption{SchoolID: cfg.SchoolID, IdPDisplayName: cfg.IdPDisplayName})
}

// samlConfigView は管理画面に返す設定と、学校の情報システム担当に渡す SP の URL。
type samlConfigView struct {
	models.SchoolSAMLConfig
	SP samlsso.SPURLs `json:"sp"`
}

// GetConfig は学校の SAML の設定を返す。設定が無ければ空の設定（disabled）を返す。
// GET /api/admin/schools/:id/saml（システム管理者と、その学校の管理者）
func (c *SAMLController) GetConfig(ctx echo.Context) error {
	schoolID, ok := schoolIDParam(ctx, "id")
	if !ok {
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": "invalid school id"})
	}
	if _, err := c.configAccess(ctx, schoolID); err != nil {
		return configAccessError(err)
	}
	cfg, err := c.svc.Config(ctx.Request().Context(), schoolID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if cfg == nil {
		cfg = &models.SchoolSAMLConfig{SchoolID: schoolID, Status: models.SAMLStatusDisabled, StudentValues: "student"}
	}
	return ctx.JSON(http.StatusOK, samlConfigView{SchoolSAMLConfig: *cfg, SP: c.svc.URLs(schoolID)})
}

type samlConfigRequest struct {
	Status              string `json:"status"`
	IdPMetadataXML      string `json:"idp_metadata_xml"`
	IdPDisplayName      string `json:"idp_display_name"`
	AttrEmail           string `json:"attr_email"`
	AttrName            string `json:"attr_name"`
	AttrAffiliation     string `json:"attr_affiliation"`
	StudentValues       string `json:"student_values"`
	AllowedEmailDomains string `json:"allowed_email_domains"`
}

// PutConfig は学校の SAML の設定を保存する。変更は監査ログに残す（メタデータの中身は残さない）。
// PUT /api/admin/schools/:id/saml（システム管理者と、その学校の管理者）
//
// 許すメールのドメインはシステム管理者だけが変えられる。学校の管理者は IdP を差し替えられるので、
// ドメインまで自由に広げられると、学校の外のアドレスのアカウントへ IdP の言うままに入れてしまう。
// ドメインはその学校が持っているとシステム管理者が確かめたものに限る。
func (c *SAMLController) PutConfig(ctx echo.Context) error {
	schoolID, ok := schoolIDParam(ctx, "id")
	if !ok {
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": "invalid school id"})
	}
	restricted, err := c.configAccess(ctx, schoolID)
	if err != nil {
		return configAccessError(err)
	}
	var req samlConfigRequest
	if err := ctx.Bind(&req); err != nil {
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request"})
	}
	if restricted {
		current, err := c.svc.Config(ctx.Request().Context(), schoolID)
		if err != nil {
			return httpapi.InternalError(err)
		}
		currentDomains := ""
		if current != nil {
			currentDomains = current.AllowedEmailDomains
		}
		if req.AllowedEmailDomains != currentDomains {
			return ctx.JSON(http.StatusForbidden, map[string]string{"error": "許可するメールのドメインは、システム管理者だけが変更できます"})
		}
	}
	cfg := &models.SchoolSAMLConfig{
		SchoolID: schoolID, Status: req.Status, IdPMetadataXML: req.IdPMetadataXML, IdPDisplayName: req.IdPDisplayName,
		AttrEmail: req.AttrEmail, AttrName: req.AttrName, AttrAffiliation: req.AttrAffiliation,
		StudentValues: req.StudentValues, AllowedEmailDomains: req.AllowedEmailDomains,
	}
	if cfg.StudentValues == "" {
		cfg.StudentValues = "student"
	}
	err = c.svc.SaveConfig(ctx.Request().Context(), cfg)
	var ve *samlsso.ValidationError
	switch {
	case errors.As(err, &ve):
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": ve.Msg})
	case errors.Is(err, samlsso.ErrSchoolNotFound):
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "school not found"})
	case errors.Is(err, samlsso.ErrDomainUsedByMicrosoft):
		return ctx.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
	case err != nil:
		return httpapi.InternalError(err)
	}
	c.audit.Record(ctx.Request().Header.Get("X-Admin-Email"), "school.saml.update", "school", schoolID, map[string]any{
		"status": cfg.Status, "idp_display_name": cfg.IdPDisplayName, "allowed_email_domains": cfg.AllowedEmailDomains,
	})
	return c.GetConfig(ctx)
}
