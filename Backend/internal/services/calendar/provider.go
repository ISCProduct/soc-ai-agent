// Package calendar は企業の面接官のカレンダー連携（SOCAIAGENT-923）。
//
// 面接官（company_users）が自分のカレンダーを OAuth で連携し、空き時間から面接の候補を作る。
// 予定の中身は保存しない。refresh token だけを暗号化して持つ。
// 第1段は Google のみ。Microsoft（Outlook）は運営用の Entra テナントができてから Provider を足す。
package calendar

import (
	"context"
	"errors"
	"slices"
	"strings"

	"golang.org/x/oauth2"
)

// ErrScopeMissing は同意画面で必要な権限のどれかが外された（Google の細かい同意で外せる）。
var ErrScopeMissing = errors.New("calendar: required scope not granted")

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
}

// GoogleProvider は Google カレンダー。
type GoogleProvider struct {
	cfg *oauth2.Config
}

func NewGoogleProvider(cfg *oauth2.Config) *GoogleProvider {
	return &GoogleProvider{cfg: cfg}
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
