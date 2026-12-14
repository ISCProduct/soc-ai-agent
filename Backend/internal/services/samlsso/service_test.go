package samlsso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/auth"

	"github.com/crewjam/saml"
)

type configRepoStub struct {
	cfgs map[uint]*models.SchoolSAMLConfig
}

func (r *configRepoStub) FindBySchoolID(_ context.Context, id uint) (*models.SchoolSAMLConfig, error) {
	return r.cfgs[id], nil
}
func (r *configRepoStub) Save(_ context.Context, cfg *models.SchoolSAMLConfig) error {
	r.cfgs[cfg.SchoolID] = cfg
	return nil
}
func (r *configRepoStub) ListWithDomains(context.Context) ([]models.SchoolSAMLConfig, error) {
	var out []models.SchoolSAMLConfig
	for _, c := range r.cfgs {
		if c.AllowedEmailDomains != "" {
			out = append(out, *c)
		}
	}
	return out, nil
}
func (r *configRepoStub) ListEnabled(context.Context) ([]models.SchoolSAMLConfig, error) {
	var out []models.SchoolSAMLConfig
	for _, c := range r.cfgs {
		if c.Status == models.SAMLStatusEnabled {
			out = append(out, *c)
		}
	}
	return out, nil
}

type schoolRepoStub struct {
	repository.SchoolRepository
	schools map[uint]*models.School
}

func (r *schoolRepoStub) FindByID(id uint) (*models.School, error) { return r.schools[id], nil }

// testIdP は署名付きの応答を作るテスト用の IdP。
type testIdP struct {
	idp *saml.IdentityProvider
	svc *Service
}

func (t *testIdP) GetServiceProvider(_ *http.Request, id string) (*saml.EntityDescriptor, error) {
	// どの学校の SP から頼まれても、その SP のメタデータを返す（学校の ID は URL から取る）
	for _, sid := range []uint{7, 8} {
		if md := t.svc.baseSP(sid).Metadata(); md.EntityID == id {
			return md, nil
		}
	}
	return nil, errors.New("unknown sp")
}

func newKeyPair(t *testing.T) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "idp.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, cert
}

// newTestEnv は学校 7（有効）と学校 8（テストだけ）を持つ SP と、テスト用の IdP を作る。
func newTestEnv(t *testing.T) (*Service, *testIdP, *configRepoStub) {
	t.Helper()
	key, cert := newKeyPair(t)
	cfgs := &configRepoStub{cfgs: map[uint]*models.SchoolSAMLConfig{}}
	schools := &schoolRepoStub{schools: map[uint]*models.School{
		7: {ID: 7, OrganizationID: 3, Name: "情報科学専門学校"},
		8: {ID: 8, OrganizationID: 3, Name: "デジタルアーツ専門学校"},
	}}
	svc := NewService(cfgs, schools, auth.NewOAuthCodeStoreWithTTL(nil, LoginRequestTTL), func() string { return "https://sp.test" })
	tidp := &testIdP{svc: svc}
	tidp.idp = &saml.IdentityProvider{
		Key:                     key,
		Certificate:             cert,
		MetadataURL:             url.URL{Scheme: "https", Host: "idp.test", Path: "/metadata"},
		SSOURL:                  url.URL{Scheme: "https", Host: "idp.test", Path: "/sso"},
		ServiceProviderProvider: tidp,
		AssertionMaker:          saml.DefaultAssertionMaker{},
	}
	raw, err := xml.Marshal(tidp.idp.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	for id, status := range map[uint]string{7: models.SAMLStatusEnabled, 8: models.SAMLStatusTesting} {
		cfgs.cfgs[id] = &models.SchoolSAMLConfig{
			SchoolID: id, Status: status, IdPMetadataXML: string(raw),
			StudentValues: "student", AllowedEmailDomains: "st.example.ac.jp, example.ac.jp",
		}
	}
	return svc, tidp, cfgs
}

// login は SP からログインを始め、IdP が本人を確かめて ACS へ送る POST を作る。
func (e *testIdP) login(t *testing.T, redirectURL string, session *saml.Session) *http.Request {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(e.idp, httptest.NewRequest(http.MethodGet, redirectURL, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("IdP が要求を受け付けない: %v", err)
	}
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, session); err != nil {
		t.Fatal(err)
	}
	form, err := req.PostBinding()
	if err != nil {
		t.Fatal(err)
	}
	return acsRequest(form.URL, form.SAMLResponse, form.RelayState)
}

func acsRequest(acsURL, samlResponse, relayState string) *http.Request {
	body := url.Values{"SAMLResponse": {samlResponse}, "RelayState": {relayState}}.Encode()
	r := httptest.NewRequest(http.MethodPost, acsURL, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func studentSession() *saml.Session {
	return &saml.Session{
		ID: "session-1", CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour),
		NameID: "nameid-taro", NameIDFormat: string(saml.PersistentNameIDFormat),
		UserEmail: "Taro@st.example.ac.jp", UserCommonName: "山田 太郎",
		UserScopedAffiliation: "student@st.example.ac.jp",
	}
}

func TestSAMLLoginFlow(t *testing.T) {
	ctx := context.Background()
	svc, idp, _ := newTestEnv(t)

	redirectURL, err := svc.StartLogin(ctx, LoginRequest{SchoolID: 7, TenantSlug: "iscgakuen", Bind: "bind-hash"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(redirectURL, "https://idp.test/sso?") || !strings.Contains(redirectURL, "RelayState=") {
		t.Fatalf("IdP への URL が違う: %s", redirectURL)
	}
	acs := idp.login(t, redirectURL, studentSession())
	_ = acs.ParseForm()
	replayBody := acs.PostForm.Encode()

	res, err := svc.HandleACS(ctx, acs, 7)
	if err != nil {
		t.Fatalf("HandleACS: %v", err)
	}
	want := Identity{SubjectKey: SubjectKey(7, "https://idp.test/metadata", "nameid-taro"), Email: "taro@st.example.ac.jp", Name: "山田 太郎", Affiliations: []string{"student"}}
	if res.Identity.SubjectKey != want.SubjectKey || res.Identity.Email != want.Email || res.Identity.Name != want.Name || res.Identity.IsStaff {
		t.Fatalf("identity = %+v, want %+v", res.Identity, want)
	}
	if res.Request.TenantSlug != "iscgakuen" || res.Request.Bind != "bind-hash" || res.School.ID != 7 {
		t.Fatalf("預けたログイン要求が戻らない: %+v", res.Request)
	}

	t.Run("同じ応答をもう一度送っても通らない", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "https://sp.test/api/auth/saml/7/acs", strings.NewReader(replayBody))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, err := svc.HandleACS(ctx, r, 7); !errors.Is(err, ErrInvalidRelayState) {
			t.Fatalf("err = %v, want ErrInvalidRelayState", err)
		}
	})
}

func TestSAMLLoginRejects(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		school  uint // ログインを始める学校
		acsFor  uint // 応答を送り込む先
		test    bool
		session func(*saml.Session)
		tamper  func(xmlDoc string) string
		wantErr error
		wantAny bool // 何かのエラーになればよい（署名の検証失敗など）
	}{
		{name: "別の学校の ACS に送り込めない", school: 7, acsFor: 8, wantErr: ErrInvalidRelayState},
		{name: "許していないドメインのメールは通さない", school: 7, acsFor: 7, session: func(s *saml.Session) { s.UserEmail = "x@evil.example.com" }, wantErr: ErrDomainNotAllowed},
		{name: "署名のあとで書き換えた応答は通さない", school: 7, acsFor: 7, tamper: func(d string) string {
			return strings.Replace(d, "Taro@st.example.ac.jp", "admin@st.example.ac.jp", 1)
		}, wantAny: true},
		{name: "テストだけの学校では、テストログインならメールが取れる", school: 8, acsFor: 8, test: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, idp, _ := newTestEnv(t)
			redirectURL, err := svc.StartLogin(ctx, LoginRequest{SchoolID: tc.school, Bind: "b", Test: tc.test})
			if err != nil {
				t.Fatal(err)
			}
			sess := studentSession()
			if tc.session != nil {
				tc.session(sess)
			}
			r := idp.login(t, redirectURL, sess)
			_ = r.ParseForm()
			resp, relay := r.PostForm.Get("SAMLResponse"), r.PostForm.Get("RelayState")
			if tc.tamper != nil {
				raw, _ := base64.StdEncoding.DecodeString(resp)
				resp = base64.StdEncoding.EncodeToString([]byte(tc.tamper(string(raw))))
			}
			acsURL := svc.URLs(tc.acsFor).ACSURL
			res, err := svc.HandleACS(ctx, acsRequest(acsURL, resp, relay), tc.acsFor)
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
			case tc.wantAny:
				if err == nil {
					t.Fatalf("書き換えた応答が通った: %+v", res.Identity)
				}
				t.Logf("弾いた理由: %v", err)
			default:
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				if res.Identity.Email != "taro@st.example.ac.jp" || !res.Request.Test {
					t.Fatalf("res = %+v", res)
				}
			}
		})
	}
}

func TestStartLoginByStatus(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		school  uint
		test    bool
		status  string
		wantErr error
	}{
		{"有効ならログインできる", 7, false, models.SAMLStatusEnabled, nil},
		{"有効ならテストログインもできる", 7, true, models.SAMLStatusEnabled, nil},
		{"テストだけの学校では、ふつうのログインはできない", 8, false, models.SAMLStatusTesting, ErrNotConfigured},
		{"使わない学校ではテストログインもできない", 7, true, models.SAMLStatusDisabled, ErrNotConfigured},
		{"設定の無い学校ではできない", 99, false, "", ErrNotConfigured},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, cfgs := newTestEnv(t)
			if c := cfgs.cfgs[tc.school]; c != nil {
				c.Status = tc.status
			}
			_, err := svc.StartLogin(ctx, LoginRequest{SchoolID: tc.school, Bind: "b", Test: tc.test})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateConfig(t *testing.T) {
	_, idp, _ := newTestEnv(t)
	raw, _ := xml.Marshal(idp.idp.Metadata())
	md := string(raw)
	cases := []struct {
		name    string
		cfg     models.SchoolSAMLConfig
		wantErr bool
	}{
		{"使わない状態なら、途中の設定でも保存できる", models.SchoolSAMLConfig{Status: models.SAMLStatusDisabled}, false},
		{"有効にするにはドメインが要る", models.SchoolSAMLConfig{Status: models.SAMLStatusEnabled, IdPMetadataXML: md}, true},
		{"有効にするにはメタデータが要る", models.SchoolSAMLConfig{Status: models.SAMLStatusTesting, AllowedEmailDomains: "example.ac.jp"}, true},
		{"読めないメタデータは保存しない", models.SchoolSAMLConfig{Status: models.SAMLStatusDisabled, IdPMetadataXML: "<x/>"}, true},
		{"正しい設定は保存できる", models.SchoolSAMLConfig{Status: models.SAMLStatusEnabled, IdPMetadataXML: md, AllowedEmailDomains: "example.ac.jp"}, false},
		{"知らない状態は保存しない", models.SchoolSAMLConfig{Status: "on"}, true},
		{"IdP の名前は100文字まで（バイト数ではなく文字数で数える）", models.SchoolSAMLConfig{Status: models.SAMLStatusDisabled, IdPDisplayName: strings.Repeat("あ", 100)}, false},
		{"IdP の名前が101文字なら保存しない", models.SchoolSAMLConfig{Status: models.SAMLStatusDisabled, IdPDisplayName: strings.Repeat("あ", 101)}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateConfig(&tc.cfg); (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestFindByEmail(t *testing.T) {
	svc, _, _ := newTestEnv(t)
	cases := []struct {
		email      string
		wantSchool uint
	}{
		{"taro@st.example.ac.jp", 7},
		{"TARO@EXAMPLE.AC.JP", 7},
		{"x@other.example.com", 0},
		{"not-an-email", 0},
	}
	for _, tc := range cases {
		cfg, err := svc.FindByEmail(context.Background(), tc.email)
		if err != nil {
			t.Fatal(err)
		}
		got := uint(0)
		if cfg != nil {
			got = cfg.SchoolID
		}
		// 学校 8 はテストだけなので、メールから探しても出てこない
		if got != tc.wantSchool {
			t.Fatalf("%s: school = %d, want %d", tc.email, got, tc.wantSchool)
		}
	}
}

func TestStartLoginSignsWhenSPKeyIsSet(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		withKey  bool
		wantSign bool
	}{
		{"鍵が無ければ署名しない", false, false},
		{"鍵があれば AuthnRequest に署名する", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newTestEnv(t)
			if tc.withKey {
				key, cert := newKeyPair(t)
				svc.SetSPKey(key, cert)
			}
			redirectURL, err := svc.StartLogin(ctx, LoginRequest{SchoolID: 7, Bind: "b"})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(redirectURL, "Signature="); got != tc.wantSign {
				t.Fatalf("署名あり = %v, want %v", got, tc.wantSign)
			}
		})
	}
}
