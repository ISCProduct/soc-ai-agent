// Package calendar は企業の面接官のカレンダー連携（SOCAIAGENT-923）。
//
// 面接官（company_users）が自分のカレンダーを OAuth で連携し、空き時間から面接の候補を作る。
// 予定の中身は保存しない。refresh token だけを暗号化して持つ。
// 第1段は Google のみ。Microsoft（Outlook）は運営用の Entra テナントができてから Provider を足す。
package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// ErrScopeMissing は同意画面で必要な権限のどれかが外された（Google の細かい同意で外せる）。
var ErrScopeMissing = errors.New("calendar: required scope not granted")

// ErrTokenRevoked は refresh token が使えなくなった（連携を外された・パスワード変更など）。再連携が要る。
var ErrTokenRevoked = errors.New("calendar: token revoked")

// Grant は認可コードを交換して得た、保存するもの。
type Grant struct {
	RefreshToken string
	Scopes       []string
}

// Provider はカレンダーのプロバイダ（Google / Microsoft）。
type Provider interface {
	// AuthURL は同意画面の URL。PKCE の challenge（S256）を付ける。
	AuthURL(state, codeVerifier string) string
	// Exchange は認可コードを交換する。必要な権限が揃っていなければ ErrScopeMissing。
	Exchange(ctx context.Context, code, codeVerifier string) (*Grant, error)
	// FreeBusy は [from, to) の予定が入っている時間だけを返す（予定の中身は受け取らない）。
	FreeBusy(ctx context.Context, refreshToken string, from, to time.Time) ([]Interval, error)
	// CreateEvent は面接の予定を作り、オンライン会議の URL を発行する。
	CreateEvent(ctx context.Context, refreshToken string, ev EventInput) (*CreatedEvent, error)
	// DeleteEvent は作った予定を消す（確定の途中で失敗したときの後始末）。
	DeleteEvent(ctx context.Context, refreshToken, eventID string) error
}

// EventInput は作る面接の予定。説明には学生の個人情報を書かない。
type EventInput struct {
	Summary     string
	Description string
	Start       time.Time
	End         time.Time
	// Attendees は他の面接官のメールアドレス（招待を送る）。
	Attendees []string
	// RequestID は会議 URL の発行の重複防止キー。
	RequestID string
}

// CreatedEvent は作った予定。
type CreatedEvent struct {
	ID         string
	MeetingURL string
}

// GoogleProvider は Google カレンダー。
type GoogleProvider struct {
	cfg *oauth2.Config
	// apiBase は Google Calendar API の接続先。テストで差し替える。
	apiBase string
}

func NewGoogleProvider(cfg *oauth2.Config) *GoogleProvider {
	return &GoogleProvider{cfg: cfg, apiBase: "https://www.googleapis.com/calendar/v3"}
}

func (g *GoogleProvider) AuthURL(state, codeVerifier string) string {
	// prompt=consent: 連携し直したときも refresh token を必ず受け取る（Google は初回の同意でしか返さない）。
	// include_granted_scopes は付けない。過去に許可した別の権限（学生の連携など）を混ぜないため。
	return g.cfg.AuthCodeURL(state,
		oauth2.AccessTypeOffline,
		oauth2.S256ChallengeOption(codeVerifier),
		oauth2.SetAuthURLParam("prompt", "consent"),
	)
}

func (g *GoogleProvider) Exchange(ctx context.Context, code, codeVerifier string) (*Grant, error) {
	tok, err := g.cfg.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return nil, err
	}
	scope, _ := tok.Extra("scope").(string)
	granted := strings.Fields(scope)
	for _, want := range g.cfg.Scopes {
		if !slices.Contains(granted, want) {
			return nil, ErrScopeMissing
		}
	}
	return &Grant{RefreshToken: tok.RefreshToken, Scopes: granted}, nil
}

// client は refresh token からアクセストークンを取り直す HTTP クライアント。アクセストークンは保存しない。
func (g *GoogleProvider) client(ctx context.Context, refreshToken string) *http.Client {
	c := g.cfg.Client(ctx, &oauth2.Token{RefreshToken: refreshToken})
	c.Timeout = 15 * time.Second
	return c
}

// do は API を呼び、2xx 以外をエラーにする。refresh token が無効なら ErrTokenRevoked。
func (g *GoogleProvider) do(ctx context.Context, refreshToken, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.apiBase+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := g.client(ctx, refreshToken).Do(req)
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			return ErrTokenRevoked
		}
		return fmt.Errorf("google calendar %s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return ErrTokenRevoked
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// 応答の本文はログに出さない（予定の情報が含まれうる）。
		return fmt.Errorf("google calendar %s %s: status %d", method, path, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (g *GoogleProvider) FreeBusy(ctx context.Context, refreshToken string, from, to time.Time) ([]Interval, error) {
	body := map[string]any{
		"timeMin": from.UTC().Format(time.RFC3339),
		"timeMax": to.UTC().Format(time.RFC3339),
		"items":   []map[string]string{{"id": "primary"}},
	}
	var res struct {
		Calendars map[string]struct {
			Busy []struct {
				Start time.Time `json:"start"`
				End   time.Time `json:"end"`
			} `json:"busy"`
			Errors []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"calendars"`
	}
	if err := g.do(ctx, refreshToken, http.MethodPost, "/freeBusy", body, &res); err != nil {
		return nil, err
	}
	cal, ok := res.Calendars["primary"]
	// 取れなかったカレンダーを空きとして扱わない（空きを仮定して候補を出さない）。
	if !ok || len(cal.Errors) > 0 {
		return nil, errors.New("google calendar freeBusy: カレンダーの空き時間を取得できませんでした")
	}
	out := make([]Interval, 0, len(cal.Busy))
	for _, b := range cal.Busy {
		out = append(out, Interval{Start: b.Start, End: b.End})
	}
	return out, nil
}

func (g *GoogleProvider) CreateEvent(ctx context.Context, refreshToken string, ev EventInput) (*CreatedEvent, error) {
	type attendee struct {
		Email string `json:"email"`
	}
	attendees := make([]attendee, 0, len(ev.Attendees))
	for _, a := range ev.Attendees {
		attendees = append(attendees, attendee{Email: a})
	}
	body := map[string]any{
		"summary":     ev.Summary,
		"description": ev.Description,
		"start":       map[string]string{"dateTime": ev.Start.Format(time.RFC3339)},
		"end":         map[string]string{"dateTime": ev.End.Format(time.RFC3339)},
		"attendees":   attendees,
		"conferenceData": map[string]any{
			"createRequest": map[string]any{
				"requestId":             ev.RequestID,
				"conferenceSolutionKey": map[string]string{"type": "hangoutsMeet"},
			},
		},
	}
	var res struct {
		ID          string `json:"id"`
		HangoutLink string `json:"hangoutLink"`
	}
	if err := g.do(ctx, refreshToken, http.MethodPost, "/calendars/primary/events?conferenceDataVersion=1&sendUpdates=all", body, &res); err != nil {
		return nil, err
	}
	return &CreatedEvent{ID: res.ID, MeetingURL: res.HangoutLink}, nil
}

func (g *GoogleProvider) DeleteEvent(ctx context.Context, refreshToken, eventID string) error {
	return g.do(ctx, refreshToken, http.MethodDelete, "/calendars/primary/events/"+url.PathEscape(eventID)+"?sendUpdates=all", nil, nil)
}
