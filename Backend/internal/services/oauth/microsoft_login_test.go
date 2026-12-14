package oauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"Backend/internal/config"
	"Backend/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

// SOCAIAGENT-985: Microsoft（Entra ID）でのログイン。実際の Entra には接続せず、
// 自前の鍵で署名した ID トークンと、discovery・JWKS・トークンを返す偽の IdP で確かめる。

const (
	msClientID = "test-client-id"
	msTenantA  = "a4c016dc-3344-4772-a9f5-36f70ba1bfc0"
	msTenantB  = "11111111-2222-3333-4444-555555555555"
	msOID      = "00000000-1111-2222-3333-444444444444"
	msNonce    = "nonce-from-login"
)

func msIssuer(tid string) string { return "https://login.microsoftonline.com/" + tid + "/v2.0" }

// fakeEntra は discovery・JWKS・トークンのエンドポイントを持つ偽の Entra。
type fakeEntra struct {
	srv *httptest.Server
	key *rsa.PrivateKey
	// トークンのエンドポイントが返す ID トークンと、受け取ったフォーム
	idToken  string
	gotForm  url.Values
	tokenErr bool
}

func newFakeEntra(t *testing.T) *fakeEntra {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeEntra{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/organizations/v2.0/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		// organizations のメタデータの issuer は {tenantid} のテンプレート（本物と同じ）
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 "https://login.microsoftonline.com/{tenantid}/v2.0",
			"authorization_endpoint": f.srv.URL + "/organizations/oauth2/v2.0/authorize",
			"token_endpoint":         f.srv.URL + "/organizations/oauth2/v2.0/token",
			"jwks_uri":               f.srv.URL + "/organizations/discovery/v2.0/keys",
			// 弱い方式を並べても、検証は RS256 だけを受け入れる
			"id_token_signing_alg_values_supported": []string{"RS256", "HS256", "none"},
		})
	})
	mux.HandleFunc("/organizations/discovery/v2.0/keys", func(w http.ResponseWriter, _ *http.Request) {
		pub := key.PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "kid": "test-kid", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/organizations/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.gotForm = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		if f.tokenErr {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"` + bodySecret + `"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fake-access-token", "token_type": "Bearer", "expires_in": 3600, "id_token": f.idToken,
		})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// sign は claims を偽の Entra の鍵（kid=test-kid）で RS256 署名する。
func (f *fakeEntra) sign(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	return signWith(t, f.key, claims)
}

func signWith(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "test-kid"
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// validClaims は学園 A のテナントの学生の、正しい ID トークンの中身。
func validClaims() jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{
		"iss": msIssuer(msTenantA), "aud": msClientID, "tid": msTenantA, "oid": msOID,
		"sub": "pairwise-sub", "nonce": msNonce, "email": "S1@A.example.ac.jp", "preferred_username": "s1@a.example.ac.jp",
		"name": "山田 太郎", "iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
}

// msOrgsStub はドメインから学園を引く。
type msOrgsStub map[string]*models.Organization

func (m msOrgsStub) FindByEmailDomain(_ context.Context, domain string) (*models.Organization, error) {
	return m[domain], nil
}

func tenantPtr(s string) *string { return &s }

// defaultMSOrgs: 学園 3（a.example.ac.jp・Microsoft・テナント A）、学園 4（b.example.ac.jp・Microsoft・テナント B）、
// 学園 5（none.example.ac.jp・方式 none）、学園 6（off.example.ac.jp・無効）。
func defaultMSOrgs() msOrgsStub {
	return msOrgsStub{
		"a.example.ac.jp":    {ID: 3, Status: models.OrgStatusActive, LoginMethod: models.OrgLoginMicrosoft, EmailDomains: "a.example.ac.jp", EntraTenantID: tenantPtr(msTenantA)},
		"b.example.ac.jp":    {ID: 4, Status: models.OrgStatusActive, LoginMethod: models.OrgLoginMicrosoft, EmailDomains: "b.example.ac.jp", EntraTenantID: tenantPtr(msTenantB)},
		"none.example.ac.jp": {ID: 5, Status: models.OrgStatusActive, LoginMethod: models.OrgLoginNone, EmailDomains: "none.example.ac.jp", EntraTenantID: tenantPtr(msTenantA)},
		"off.example.ac.jp":  {ID: 6, Status: models.OrgStatusDisabled, LoginMethod: models.OrgLoginMicrosoft, EmailDomains: "off.example.ac.jp", EntraTenantID: tenantPtr(msTenantA)},
	}
}

func newMicrosoftTestService(t *testing.T, f *fakeEntra, repo *oauthUserRepoStub) *OAuthService {
	t.Helper()
	svc := NewOAuthService(repo, &config.OAuthConfig{
		Microsoft: &oauth2.Config{
			ClientID: msClientID, ClientSecret: "test-client-secret", RedirectURL: "https://api.test/api/auth/microsoft/callback",
			Scopes: []string{"openid", "profile", "email"},
			Endpoint: oauth2.Endpoint{
				AuthURL:  f.srv.URL + "/organizations/oauth2/v2.0/authorize",
				TokenURL: f.srv.URL + "/organizations/oauth2/v2.0/token",
			},
		},
		MicrosoftTenant: "organizations",
	}, nil)
	svc.msAuthority = f.srv.URL
	svc.SetMicrosoftOrganizations(defaultMSOrgs())
	return svc
}

func TestVerifyMicrosoftIDToken(t *testing.T) {
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		mutate  func(c jwt.MapClaims)
		nonce   string
		key     *rsa.PrivateKey // nil なら偽の Entra の鍵
		wantErr bool
	}{
		{name: "正しいトークンは通る", mutate: func(jwt.MapClaims) {}, nonce: msNonce},
		{name: "iss が tid と合わない", mutate: func(c jwt.MapClaims) { c["iss"] = msIssuer(msTenantB) }, nonce: msNonce, wantErr: true},
		{name: "iss が別のホスト", mutate: func(c jwt.MapClaims) { c["iss"] = "https://evil.example.com/" + msTenantA + "/v2.0" }, nonce: msNonce, wantErr: true},
		{name: "iss がテンプレートのまま", mutate: func(c jwt.MapClaims) { c["iss"] = msIssuer("{tenantid}") }, nonce: msNonce, wantErr: true},
		{name: "tid が GUID でない（iss も合わせてある）", mutate: func(c jwt.MapClaims) {
			c["tid"] = "organizations"
			c["iss"] = msIssuer("organizations")
		}, nonce: msNonce, wantErr: true},
		{name: "tid が大文字の GUID", mutate: func(c jwt.MapClaims) {
			c["tid"] = strings.ToUpper(msTenantA)
			c["iss"] = msIssuer(strings.ToUpper(msTenantA))
		}, nonce: msNonce, wantErr: true},
		{name: "tid が無い", mutate: func(c jwt.MapClaims) { delete(c, "tid") }, nonce: msNonce, wantErr: true},
		{name: "aud が別のアプリ", mutate: func(c jwt.MapClaims) { c["aud"] = "other-client-id" }, nonce: msNonce, wantErr: true},
		{name: "期限切れ", mutate: func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() }, nonce: msNonce, wantErr: true},
		{name: "nonce が違う", mutate: func(jwt.MapClaims) {}, nonce: "other-nonce", wantErr: true},
		{name: "nonce の Cookie が無い", mutate: func(jwt.MapClaims) {}, nonce: "", wantErr: true},
		{name: "トークンに nonce が無い", mutate: func(c jwt.MapClaims) { delete(c, "nonce") }, nonce: msNonce, wantErr: true},
		{name: "oid が無い", mutate: func(c jwt.MapClaims) { delete(c, "oid") }, nonce: msNonce, wantErr: true},
		{name: "oid が GUID でない", mutate: func(c jwt.MapClaims) { c["oid"] = "x:y" }, nonce: msNonce, wantErr: true},
		{name: "別の鍵で署名", mutate: func(jwt.MapClaims) {}, nonce: msNonce, key: otherKey, wantErr: true},
	}
	f := newFakeEntra(t)
	svc := newMicrosoftTestService(t, f, &oauthUserRepoStub{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validClaims()
			tt.mutate(c)
			key := tt.key
			if key == nil {
				key = f.key
			}
			claims, err := svc.verifyMicrosoftIDToken(context.Background(), signWith(t, key, c), tt.nonce)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("通ってしまった: %+v", claims)
				}
				if !errors.Is(err, ErrMicrosoftInvalidIDToken) {
					t.Fatalf("err = %v, want ErrMicrosoftInvalidIDToken", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if claims.TenantID != msTenantA || claims.ObjectID != msOID {
				t.Fatalf("claims = %+v", claims)
			}
		})
	}
}

// 署名方式は RS256 に固定する。HS256（公開鍵などを共有鍵にした偽造）と none は受け入れない。
func TestVerifyMicrosoftIDToken_RejectsOtherAlgorithms(t *testing.T) {
	f := newFakeEntra(t)
	svc := newMicrosoftTestService(t, f, &oauthUserRepoStub{})
	tests := []struct {
		name string
		sign func() string
	}{
		{"HS256", func() string {
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims())
			tok.Header["kid"] = "test-kid"
			s, err := tok.SignedString(f.key.PublicKey.N.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			return s
		}},
		{"none", func() string {
			tok := jwt.NewWithClaims(jwt.SigningMethodNone, validClaims())
			s, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := svc.verifyMicrosoftIDToken(context.Background(), tt.sign(), msNonce); !errors.Is(err, ErrMicrosoftInvalidIDToken) {
				t.Fatalf("err = %v, want ErrMicrosoftInvalidIDToken", err)
			}
		})
	}
}

func TestLoginWithMicrosoft(t *testing.T) {
	withdrawnAt := time.Now()
	base := microsoftClaims{TenantID: msTenantA, ObjectID: msOID, Email: "S1@A.example.ac.jp", PreferredUsername: "s1@a.example.ac.jp", Name: "山田 太郎"}
	subject := "microsoft:" + msTenantA + ":" + msOID
	tests := []struct {
		name        string
		mutate      func(c *microsoftClaims)
		tenantOrgID uint
		byOAuth     map[string]*models.User
		byEmail     map[string]*models.User
		wantErr     error
		wantCreated bool
		wantUserID  uint
	}{
		{name: "初めての学生は学園の学生として作る（学校は決めない）", wantCreated: true, wantUserID: 100},
		{name: "学園のサブドメインから始めても学園が同じなら通る", tenantOrgID: 3, wantCreated: true, wantUserID: 100},
		{
			name:    "tid＋oid で見つかればそのアカウント（メール・表示名が変わっても同じ）",
			mutate:  func(c *microsoftClaims) { c.Email = "renamed@a.example.ac.jp" },
			byOAuth: map[string]*models.User{subject: {ID: 7, Email: "s1@a.example.ac.jp", OrganizationID: 3}},
			// 同じメールのアカウントがあっても、tid＋oid の一致が先
			byEmail:    map[string]*models.User{"renamed@a.example.ac.jp": {ID: 8}},
			wantUserID: 7,
		},
		{
			name:       "先生・職員のアカウントも tid＋oid で見つかれば従来の権限でログインする",
			byOAuth:    map[string]*models.User{subject: {ID: 9, Email: "t1@a.example.ac.jp", OrganizationID: 3, IsAdmin: true}},
			wantUserID: 9,
		},
		{
			name:        "email が無ければメールの形の preferred_username を使う",
			mutate:      func(c *microsoftClaims) { c.Email = "" },
			wantCreated: true, wantUserID: 100,
		},
		{
			name:    "email も メールの形の preferred_username も無ければ拒否",
			mutate:  func(c *microsoftClaims) { c.Email, c.PreferredUsername = "", "s1" },
			wantErr: ErrMicrosoftDomainNotAllowed,
		},
		{
			name:    "許可テナントの人でも、メールのドメインが学園のドメインでなければ拒否",
			mutate:  func(c *microsoftClaims) { c.Email = "s1@gn.a.example.ac.jp" },
			wantErr: ErrMicrosoftDomainNotAllowed,
		},
		{
			name:    "学園のドメインでも tid が許可テナントでなければ拒否",
			mutate:  func(c *microsoftClaims) { c.TenantID = msTenantB },
			wantErr: ErrMicrosoftTenantNotAllowed,
		},
		{
			name:    "別の学園のドメインを名乗っても、テナントが違えば拒否",
			mutate:  func(c *microsoftClaims) { c.Email = "s1@b.example.ac.jp" },
			wantErr: ErrMicrosoftTenantNotAllowed,
		},
		{
			name:    "方式が none の学園は使えない",
			mutate:  func(c *microsoftClaims) { c.Email = "s1@none.example.ac.jp" },
			wantErr: ErrMicrosoftUnavailable,
		},
		{
			name:    "無効な学園は拒否",
			mutate:  func(c *microsoftClaims) { c.Email = "s1@off.example.ac.jp" },
			wantErr: ErrMicrosoftTenantNotAllowed,
		},
		{
			name:    "同じメールの既存アカウントには自動で結び付けない",
			byEmail: map[string]*models.User{"s1@a.example.ac.jp": {ID: 11, Email: "s1@a.example.ac.jp", OrganizationID: 3, IsAdmin: true}},
			wantErr: ErrOAuthEmailAccountExists,
		},
		{
			name:        "別の学園のサブドメインから始めたら拒否",
			tenantOrgID: 4,
			wantErr:     ErrMicrosoftTenantMismatch,
		},
		{
			name:    "tid＋oid のアカウントが別の学園にいれば拒否（システム管理者も例外にしない）",
			byOAuth: map[string]*models.User{subject: {ID: 12, OrganizationID: 4, IsAdmin: true}},
			wantErr: ErrMicrosoftTenantMismatch,
		},
		{
			name:    "退会したアカウントではログインできない",
			byOAuth: map[string]*models.User{subject: {ID: 13, OrganizationID: 3, WithdrawnAt: &withdrawnAt}},
			wantErr: ErrMicrosoftAccountWithdrawn,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("USER_SECRET", userSecret)
			t.Setenv("ADMIN_SECRET", adminSecret)
			repo := &oauthUserRepoStub{byOAuth: tt.byOAuth, byEmail: tt.byEmail}
			svc := NewOAuthService(repo, &config.OAuthConfig{}, nil)
			svc.SetMicrosoftOrganizations(defaultMSOrgs())
			c := base
			if tt.mutate != nil {
				tt.mutate(&c)
			}
			resp, err := svc.loginWithMicrosoft(context.Background(), &c, tt.tenantOrgID)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if len(repo.created)+len(repo.updated) != 0 {
					t.Fatalf("拒否したのにアカウントを書き換えた")
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if resp.UserID != tt.wantUserID || resp.OAuthProvider != MicrosoftProvider {
				t.Fatalf("resp = %+v", resp)
			}
			if got := len(repo.created) == 1; got != tt.wantCreated {
				t.Fatalf("created = %d, want %v", len(repo.created), tt.wantCreated)
			}
			if tt.wantCreated {
				u := repo.created[0]
				if u.OrganizationID != 3 || u.SchoolID != nil || u.Role != models.UserRoleStudent || u.IsAdmin ||
					u.OAuthProvider != MicrosoftProvider || u.OAuthID != msTenantA+":"+msOID ||
					u.Email != "s1@a.example.ac.jp" || u.EmailVerifiedAt == nil {
					t.Fatalf("作ったアカウントが違う: %+v", u)
				}
				if resp.Token != "" {
					t.Fatal("新規の学生に管理者トークンを出した")
				}
			}
		})
	}
}

// 偽の IdP でコードの交換から通す。PKCE の verifier をトークンのエンドポイントへ送ること、
// 失敗の応答の本文をエラーに入れないことを確かめる。
func TestHandleMicrosoftCallback_FakeIdP(t *testing.T) {
	t.Setenv("USER_SECRET", userSecret)
	f := newFakeEntra(t)
	f.idToken = f.sign(t, validClaims())
	repo := &oauthUserRepoStub{}
	svc := newMicrosoftTestService(t, f, repo)

	resp, err := svc.HandleMicrosoftCallback(context.Background(), "auth-code", "pkce-verifier", msNonce, 0)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if resp.Email != "s1@a.example.ac.jp" || len(repo.created) != 1 {
		t.Fatalf("resp = %+v created = %d", resp, len(repo.created))
	}
	if f.gotForm.Get("code") != "auth-code" || f.gotForm.Get("code_verifier") != "pkce-verifier" {
		t.Fatalf("トークンのエンドポイントへ送った値が違う: code=%q code_verifier=%q", f.gotForm.Get("code"), f.gotForm.Get("code_verifier"))
	}

	t.Run("nonce が違えば作らない", func(t *testing.T) {
		repo := &oauthUserRepoStub{}
		svc := newMicrosoftTestService(t, f, repo)
		if _, err := svc.HandleMicrosoftCallback(context.Background(), "auth-code", "pkce-verifier", "other", 0); !errors.Is(err, ErrMicrosoftInvalidIDToken) {
			t.Fatalf("err = %v", err)
		}
		if len(repo.created) != 0 {
			t.Fatal("作ってしまった")
		}
	})
	t.Run("トークンの交換の失敗は本文をエラーに入れない", func(t *testing.T) {
		f.tokenErr = true
		defer func() { f.tokenErr = false }()
		_, err := svc.HandleMicrosoftCallback(context.Background(), "auth-code", "pkce-verifier", msNonce, 0)
		if err == nil || strings.Contains(err.Error(), bodySecret) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Microsoft の設定が無ければ使えない", func(t *testing.T) {
		svc := NewOAuthService(repo, &config.OAuthConfig{}, nil)
		svc.SetMicrosoftOrganizations(defaultMSOrgs())
		if _, err := svc.HandleMicrosoftCallback(context.Background(), "c", "v", "n", 0); !errors.Is(err, ErrMicrosoftUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMicrosoftAuthURL(t *testing.T) {
	f := newFakeEntra(t)
	svc := newMicrosoftTestService(t, f, &oauthUserRepoStub{})
	raw := svc.MicrosoftAuthURL("state-1", "pkce-verifier", msNonce, "S1@A.example.ac.jp")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	want := map[string]string{
		"client_id":             msClientID,
		"response_type":         "code",
		"response_mode":         "query",
		"scope":                 "openid profile email",
		"state":                 "state-1",
		"nonce":                 msNonce,
		"code_challenge_method": "S256",
		"code_challenge":        oauth2.S256ChallengeFromVerifier("pkce-verifier"),
		"login_hint":            "s1@a.example.ac.jp",
		"domain_hint":           "a.example.ac.jp",
		"redirect_uri":          "https://api.test/api/auth/microsoft/callback",
	}
	for k, v := range want {
		if got := q.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if q.Has("code_verifier") {
		t.Error("verifier そのものを URL に載せた")
	}
}

func TestMicrosoftOrganizationForEmail(t *testing.T) {
	f := newFakeEntra(t)
	svc := newMicrosoftTestService(t, f, &oauthUserRepoStub{})
	tests := []struct {
		email  string
		wantID uint
	}{
		{"s1@a.example.ac.jp", 3},
		{"S1@A.EXAMPLE.AC.JP", 3},
		{"s1@none.example.ac.jp", 0}, // 方式が none
		{"s1@off.example.ac.jp", 0},  // 無効な学園
		{"s1@unknown.example.com", 0},
		{"not-an-email", 0},
	}
	for _, tt := range tests {
		t.Run(tt.email, func(t *testing.T) {
			org, err := svc.MicrosoftOrganizationForEmail(context.Background(), tt.email)
			if err != nil {
				t.Fatal(err)
			}
			var got uint
			if org != nil {
				got = org.ID
			}
			if got != tt.wantID {
				t.Fatalf("got %d want %d", got, tt.wantID)
			}
		})
	}
}
