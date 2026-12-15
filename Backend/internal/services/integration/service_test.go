package integration

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/integration/integrationtest"

	"github.com/golang-jwt/jwt/v5"
)

// 合成値のみ。実在の秘密は使わない。
const testTokenSecret = "test-integration-secret"

func mustIssue(t *testing.T, s *Service, kind string, scopes ...string) *Issued {
	t.Helper()
	got, err := s.Issue(context.Background(), IssueInput{SchoolID: 7, Name: "テスト連携", Kind: kind, Scopes: scopes, CreatedBy: 1})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return got
}

func TestIssue_Validation(t *testing.T) {
	tests := []struct {
		name   string
		in     IssueInput
		wantOK bool
	}{
		{"OAuth を発行できる", IssueInput{SchoolID: 1, Name: "ポータル", Kind: models.IntegrationClientKindOAuth, Scopes: []string{ScopeCompaniesRead}}, true},
		{"API キーを発行できる", IssueInput{SchoolID: 1, Name: "ポータル", Kind: models.IntegrationClientKindAPIKey, Scopes: []string{ScopeExamReportsWrite}}, true},
		{"名前が空", IssueInput{SchoolID: 1, Name: "  ", Kind: models.IntegrationClientKindOAuth, Scopes: []string{ScopeCompaniesRead}}, false},
		{"名前が長すぎる", IssueInput{SchoolID: 1, Name: strings.Repeat("あ", 101), Kind: models.IntegrationClientKindOAuth, Scopes: []string{ScopeCompaniesRead}}, false},
		{"種類が不正", IssueInput{SchoolID: 1, Name: "ポータル", Kind: "saml", Scopes: []string{ScopeCompaniesRead}}, false},
		{"権限が空", IssueInput{SchoolID: 1, Name: "ポータル", Kind: models.IntegrationClientKindOAuth}, false},
		{"不明な権限", IssueInput{SchoolID: 1, Name: "ポータル", Kind: models.IntegrationClientKindOAuth, Scopes: []string{"admin:all"}}, false},
		{"学校が無い", IssueInput{Name: "ポータル", Kind: models.IntegrationClientKindOAuth, Scopes: []string{ScopeCompaniesRead}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewService(integrationtest.NewFakeRepo(), testTokenSecret)
			got, err := s.Issue(context.Background(), tt.in)
			if !tt.wantOK {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("err = %v, want ValidationError", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Issue: %v", err)
			}
			secret := got.ClientSecret + got.APIKey
			if secret == "" {
				t.Fatal("秘密の値が返っていない")
			}
			if strings.Contains(got.Client.SecretHash, secret) || got.Client.SecretHash == hashSecret("") {
				t.Fatal("秘密の値そのものを保存している")
			}
			if (tt.in.Kind == models.IntegrationClientKindAPIKey) != (got.APIKey != "") {
				t.Fatalf("種類と返す値が合わない: kind=%s", tt.in.Kind)
			}
		})
	}
}

func TestIssue_ScopesAreNormalized(t *testing.T) {
	s := NewService(integrationtest.NewFakeRepo(), testTokenSecret)
	got := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeJobPostingsWrite, ScopeCompaniesRead, ScopeJobPostingsWrite)
	if got.Client.Scopes != "companies:read job_postings:write" {
		t.Fatalf("scopes = %q", got.Client.Scopes)
	}
}

func TestIssueToken(t *testing.T) {
	repo := integrationtest.NewFakeRepo()
	s := NewService(repo, testTokenSecret)
	oauth := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeCompaniesRead, ScopeExamReportsWrite)
	apiKey := mustIssue(t, s, models.IntegrationClientKindAPIKey, ScopeCompaniesRead)
	revoked := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeCompaniesRead)
	if _, _, err := s.Revoke(context.Background(), revoked.Client.ID); err != nil {
		t.Fatal(err)
	}
	apiKeyID, apiKeySecret, _ := strings.Cut(apiKey.APIKey, ".")

	tests := []struct {
		name       string
		clientID   string
		secret     string
		scope      string
		wantErr    error
		wantScopes []string
	}{
		{"全権限で発行", oauth.Client.ClientID, oauth.ClientSecret, "", nil, []string{ScopeCompaniesRead, ScopeExamReportsWrite}},
		{"一部の権限で発行", oauth.Client.ClientID, oauth.ClientSecret, ScopeCompaniesRead, nil, []string{ScopeCompaniesRead}},
		{"許されていない権限", oauth.Client.ClientID, oauth.ClientSecret, ScopeJobPostingsWrite, ErrInvalidScope, nil},
		{"秘密が違う", oauth.Client.ClientID, "wrong", "", ErrInvalidClient, nil},
		{"存在しない client_id", "ic_unknown", oauth.ClientSecret, "", ErrInvalidClient, nil},
		{"停止済み", revoked.Client.ClientID, revoked.ClientSecret, "", ErrInvalidClient, nil},
		{"API キー用の認証情報では発行しない", apiKeyID, apiKeySecret, "", ErrInvalidClient, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, scopes, err := s.IssueToken(context.Background(), tt.clientID, tt.secret, tt.scope)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && !slices.Equal(scopes, tt.wantScopes) {
				t.Fatalf("scopes = %v, want %v", scopes, tt.wantScopes)
			}
		})
	}

	t.Run("署名鍵が無ければ 503 相当", func(t *testing.T) {
		_, _, err := NewService(repo, "").IssueToken(context.Background(), oauth.Client.ClientID, oauth.ClientSecret, "")
		if !errors.Is(err, ErrTokenUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestAuthenticateBearer(t *testing.T) {
	repo := integrationtest.NewFakeRepo()
	s := NewService(repo, testTokenSecret)
	ctx := context.Background()
	issued := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeCompaniesRead, ScopeExamReportsWrite)
	token, _, err := s.IssueToken(ctx, issued.Client.ClientID, issued.ClientSecret, "")
	if err != nil {
		t.Fatal(err)
	}

	signWith := func(secret string, aud string, exp time.Time) string {
		claims := tokenClaims{Scope: ScopeCompaniesRead, RegisteredClaims: jwt.RegisteredClaims{
			Subject: issued.Client.ClientID, Audience: jwt.ClaimStrings{aud},
			IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(exp),
		}}
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	studentJWT, err := middleware.GenerateJWT(1, "student@example.com", "student-secret")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		token string
		ok    bool
	}{
		{"発行したトークンは通る", token, true},
		{"学生 JWT は通らない", studentJWT, false},
		{"別の鍵で署名", signWith("other-secret", TokenAudience, time.Now().Add(time.Minute)), false},
		{"aud が違う", signWith(testTokenSecret, "students", time.Now().Add(time.Minute)), false},
		{"期限切れ", signWith(testTokenSecret, TokenAudience, time.Now().Add(-time.Minute)), false},
		{"壊れた値", "not-a-token", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := s.AuthenticateBearer(ctx, tt.token)
			if !tt.ok {
				if !errors.Is(err, ErrUnauthorized) {
					t.Fatalf("err = %v, want ErrUnauthorized", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// 学校は DB の認証情報の行から決まる。
			if p.SchoolID != 7 || p.ClientID != issued.Client.ClientID {
				t.Fatalf("principal = %+v", p)
			}
		})
	}

	t.Run("権限を減らすと期限内のトークンからも外れる", func(t *testing.T) {
		repo.Clients[issued.Client.ClientID].Scopes = ScopeCompaniesRead
		p, err := s.AuthenticateBearer(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.Scopes, []string{ScopeCompaniesRead}) {
			t.Fatalf("scopes = %v", p.Scopes)
		}
	})

	t.Run("停止すると期限内のトークンでも通らない", func(t *testing.T) {
		if _, _, err := s.Revoke(ctx, issued.Client.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AuthenticateBearer(ctx, token); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("err = %v, want ErrUnauthorized", err)
		}
	})
}

func TestAuthenticateAPIKey(t *testing.T) {
	repo := integrationtest.NewFakeRepo()
	s := NewService(repo, "")
	ctx := context.Background()
	key := mustIssue(t, s, models.IntegrationClientKindAPIKey, ScopeCompaniesRead).APIKey
	oauth := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeCompaniesRead)
	keyID, _, _ := strings.Cut(key, ".")

	tests := []struct {
		name string
		key  string
		ok   bool
	}{
		{"発行したキーは通る（署名鍵が無くても使える）", key, true},
		{"秘密が違う", keyID + ".0000", false},
		{"区切りが無い", keyID, false},
		{"OAuth の client_id と秘密を API キーとしては使えない", oauth.Client.ClientID + "." + oauth.ClientSecret, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := s.AuthenticateAPIKey(ctx, tt.key)
			if tt.ok != (err == nil) {
				t.Fatalf("err = %v, ok want %v", err, tt.ok)
			}
			if tt.ok && (p.SchoolID != 7 || !p.HasScope(ScopeCompaniesRead)) {
				t.Fatalf("principal = %+v", p)
			}
			if tt.ok && repo.Clients[keyID].LastUsedAt == nil {
				t.Fatal("最終利用日時が記録されていない")
			}
		})
	}
}

func TestRevoke_IsIdempotent(t *testing.T) {
	s := NewService(integrationtest.NewFakeRepo(), testTokenSecret)
	issued := mustIssue(t, s, models.IntegrationClientKindOAuth, ScopeCompaniesRead)
	for i, wantChanged := range []bool{true, false} {
		c, changed, err := s.Revoke(context.Background(), issued.Client.ID)
		if err != nil || changed != wantChanged || c.Status != models.IntegrationClientStatusRevoked {
			t.Fatalf("回目=%d changed=%v status=%s err=%v", i+1, changed, c.Status, err)
		}
	}
}
