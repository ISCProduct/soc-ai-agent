// Package contact はお問い合わせフォームの HTTP ハンドラ（SOCAIAGENT-895）。
package contact

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"Backend/internal/middleware"
	"Backend/internal/models"
	contactsvc "Backend/internal/services/contact"

	"github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
)

// 入力の上限。DB の列幅（contact_inquiries）と揃える。
const (
	maxNameRunes  = 100
	maxEmailBytes = 254 // RFC 5321 のアドレス長の上限
	maxBodyRunes  = 5000
)

type Controller struct {
	service *contactsvc.Service
}

func NewController(service *contactsvc.Service) *Controller {
	return &Controller{service: service}
}

type submitRequest struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Body     string `json:"body"`
}

// Submit POST /api/contact
// 未ログインでも送れる。ログイン中（EchoOptionalUserAuth が実行者を載せたとき）はユーザー ID を紐づける。
func (c *Controller) Submit(ctx echo.Context) error {
	var req submitRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "入力を読み取れませんでした")
	}
	in := contactsvc.Input{
		Category: strings.TrimSpace(req.Category),
		Name:     strings.TrimSpace(req.Name),
		Email:    strings.TrimSpace(req.Email),
		Body:     strings.TrimSpace(req.Body),
	}
	if msg := validate(in); msg != "" {
		return echo.NewHTTPError(http.StatusBadRequest, msg)
	}
	if uid, ok := middleware.UserIDFromContext(ctx.Request().Context()); ok {
		in.UserID = &uid
	}

	q, err := c.service.Submit(ctx.Request().Context(), in)
	if errors.Is(err, contactsvc.ErrUnavailable) {
		// 通知先・送信手段が無い。受け付けたふりをしない
		slog.Error("contact inquiry rejected: CONTACT_NOTIFY_EMAILS or mail transport is not configured")
		return echo.NewHTTPError(http.StatusServiceUnavailable, "現在お問い合わせを受け付けられません。時間をおいて再度お試しください。")
	}
	if err != nil {
		// DB のエラー文には入力値が混ざりうるので、原因の型とエラー番号だけ残す
		slog.Error("contact inquiry save failed", errorKind(err)...)
		return echo.NewHTTPError(http.StatusInternalServerError, "送信に失敗しました。時間をおいて再度お試しください。")
	}
	return ctx.JSON(http.StatusCreated, map[string]any{"id": q.ID, "message": "お問い合わせを受け付けました。"})
}

// validate は入力の問題を利用者向けの文で返す。問題が無ければ空文字列。
func validate(in contactsvc.Input) string {
	if _, ok := models.ContactCategoryLabels[in.Category]; !ok {
		return "お問い合わせの種別を選んでください"
	}
	if in.Name == "" {
		return "お名前を入力してください"
	}
	// 名前は通知の本文に1行で載るので、改行などで運営の文に見せかけさせない
	if strings.ContainsFunc(in.Name, isLineBreakOrControl) {
		return "お名前に改行や制御文字は使えません"
	}
	if utf8.RuneCountInString(in.Name) > maxNameRunes {
		return "お名前は100文字以内で入力してください"
	}
	if in.Email == "" {
		return "返信先のメールアドレスを入力してください"
	}
	if len(in.Email) > maxEmailBytes || strings.ContainsFunc(in.Email, isLineBreakOrControl) || !isPlainEmail(in.Email) {
		return "メールアドレスの形式が正しくありません"
	}
	if in.Body == "" {
		return "お問い合わせ内容を入力してください"
	}
	if utf8.RuneCountInString(in.Body) > maxBodyRunes {
		return "お問い合わせ内容は5000文字以内で入力してください"
	}
	return ""
}

// isLineBreakOrControl は制御文字（改行を含む）と、Unicode の行区切り・段落区切り（U+2028/U+2029。メーラーによっては改行として表示する）。
func isLineBreakOrControl(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// isPlainEmail は表示名や改行を含まない、アドレスだけの形式か。
func isPlainEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s[strings.LastIndex(s, "@")+1:], ".")
}

// errorKind はログに出してよい原因の情報（いちばん内側のエラーの型と、MySQL のエラー番号）。
func errorKind(err error) []any {
	inner := err
	for u := errors.Unwrap(inner); u != nil; u = errors.Unwrap(inner) {
		inner = u
	}
	attrs := []any{"error_type", fmt.Sprintf("%T", inner)}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		attrs = append(attrs, "mysql_code", me.Number)
	}
	return attrs
}
