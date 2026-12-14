// Package samlsso は学校ごとの SAML ログイン（SP 側）を扱う（SOCAIAGENT-858）。
//
// 流れ：ログイン画面 → StartLogin で IdP へ → IdP が ACS へ POST → HandleACS で検証して本人を取り出す。
// IdP からの POST は別サイトからの送信なので、SameSite=Lax の Cookie は届かない。そのため、
// ログイン要求（AuthnRequest の ID・学校・戻り先）は Cookie ではなくサーバー側に預け、
// RelayState には預け先の推測できない ID だけを載せる（SAML の RelayState は 80 バイトまで）。
package samlsso

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
	"unicode/utf8"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/auth"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	dsig "github.com/russellhaering/goxmldsig"
)

// LoginRequestTTL はログイン要求を預ける時間。IdP でのパスワード入力・多要素認証を待つ。
const LoginRequestTTL = 10 * time.Minute

// relayBind は預け先から取り出すときの照合値。RelayState の ID そのものが推測できない値なので、
// 照合はブラウザではなく ID で行う（ブラウザの照合は、ログイン後のコード交換で bind が行う）。
const relayBind = "saml-relay"

var (
	// ErrNotConfigured は学校に設定が無い、または今の状態では受け付けないとき。
	ErrNotConfigured = errors.New("saml: not configured for this school")
	// ErrSchoolNotFound は学校が無いとき。
	ErrSchoolNotFound = errors.New("saml: school not found")
	// ErrDomainUsedByMicrosoft は許すドメインが、ログイン方式を Microsoft にした学園のドメインと重なるとき（SOCAIAGENT-985）。
	// 同じドメインは1つの方式にしか設定できない。
	ErrDomainUsedByMicrosoft = errors.New("このドメインは Microsoft でログインする学園で使われています")
	// ErrInvalidRelayState は RelayState が無い・期限切れ・使用済み・別の学校のものとき。
	ErrInvalidRelayState = errors.New("saml: invalid relay state")
)

// LoginRequest はログイン要求として預ける中身。
type LoginRequest struct {
	RequestID  string `json:"request_id"`
	SchoolID   uint   `json:"school_id"`
	TenantSlug string `json:"tenant_slug"`
	Bind       string `json:"bind"`
	// Test はテストログイン。ログインはさせず、受け取った属性を見せるだけ。
	Test bool `json:"test"`
}

// ACSResult は検証済みの応答から取り出した結果。
type ACSResult struct {
	Request    LoginRequest
	School     *models.School
	Identity   Identity
	Attributes map[string][]string
}

// Service は学校ごとの SP を組み立て、ログインの開始と ACS の検証を行う。
type Service struct {
	configs repository.SchoolSAMLConfigRepository
	schools repository.SchoolRepository
	relay   *auth.OAuthCodeStore
	baseURL func() string
	// SP の鍵（任意）。設定すると AuthnRequest に署名し、暗号化された応答も読める。
	spKey  crypto.Signer
	spCert *x509.Certificate
	// orgs はログインの設定をした学園。Microsoft の学園のドメインとの重複を確かめる（SOCAIAGENT-985）。
	orgs LoginOrganizationLister
}

// LoginOrganizationLister はメールのドメインかテナントを設定した学園を返す（repositories.OrganizationRepository）。
type LoginOrganizationLister interface {
	ListWithLoginSettings(ctx context.Context) ([]models.Organization, error)
}

// SetOrganizations は学園のドメインとの重複を確かめるために注入する。
// 未注入なら、許すドメインを入れた設定は保存しない（fail-closed）。
func (s *Service) SetOrganizations(l LoginOrganizationLister) {
	s.orgs = l
}

func NewService(configs repository.SchoolSAMLConfigRepository, schools repository.SchoolRepository, relay *auth.OAuthCodeStore, baseURL func() string) *Service {
	return &Service{configs: configs, schools: schools, relay: relay, baseURL: baseURL}
}

// SetSPKey は SP の鍵と証明書を設定する。
func (s *Service) SetSPKey(key crypto.Signer, cert *x509.Certificate) {
	s.spKey, s.spCert = key, cert
}

// SPURLs は学校の SP の URL（エンティティID＝メタデータの URL、ACS の URL）。学校の情報システム担当に渡す。
type SPURLs struct {
	EntityID    string `json:"entity_id"`
	ACSURL      string `json:"acs_url"`
	MetadataURL string `json:"metadata_url"`
}

func (s *Service) URLs(schoolID uint) SPURLs {
	base := fmt.Sprintf("%s/api/auth/saml/%d", s.baseURL(), schoolID)
	return SPURLs{EntityID: base + "/metadata", ACSURL: base + "/acs", MetadataURL: base + "/metadata"}
}

// ParseIdPMetadata は IdP のメタデータを読み、ログインに使えるか（SSO の宛先と署名の証明書があるか）を確かめる。
func ParseIdPMetadata(raw string) (*saml.EntityDescriptor, error) {
	ed, err := samlsp.ParseMetadata([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("IdP のメタデータを読めません: %w", err)
	}
	if len(ed.IDPSSODescriptors) == 0 {
		return nil, errors.New("IdP のメタデータに IDPSSODescriptor がありません")
	}
	sp := saml.ServiceProvider{IDPMetadata: ed}
	if sp.GetSSOBindingLocation(saml.HTTPRedirectBinding) == "" {
		return nil, errors.New("IdP のメタデータに HTTP-Redirect の SSO の宛先がありません")
	}
	hasSigning := false
	for _, d := range ed.IDPSSODescriptors {
		for _, kd := range d.KeyDescriptors {
			if (kd.Use == "" || kd.Use == "signing") && len(kd.KeyInfo.X509Data.X509Certificates) > 0 {
				hasSigning = true
			}
		}
	}
	if !hasSigning {
		return nil, errors.New("IdP のメタデータに署名の証明書がありません")
	}
	return ed, nil
}

func (s *Service) serviceProvider(cfg *models.SchoolSAMLConfig) (*saml.ServiceProvider, error) {
	ed, err := ParseIdPMetadata(cfg.IdPMetadataXML)
	if err != nil {
		return nil, err
	}
	sp := s.baseSP(cfg.SchoolID)
	sp.IDPMetadata = ed
	return sp, nil
}

func (s *Service) baseSP(schoolID uint) *saml.ServiceProvider {
	u := s.URLs(schoolID)
	acs, _ := url.Parse(u.ACSURL)
	meta, _ := url.Parse(u.MetadataURL)
	return &saml.ServiceProvider{
		EntityID:    u.EntityID,
		Key:         s.spKey,
		Certificate: s.spCert,
		AcsURL:      *acs,
		MetadataURL: *meta,
		// 鍵があれば AuthnRequest に署名する（空だと鍵があっても署名しない）。署名を求める IdP のため
		SignatureMethod: signatureMethod(s.spKey),
		// IdP から突然届く応答（こちらが頼んでいないログイン）は受け付けない
		AllowIDPInitiated: false,
	}
}

// signatureMethod は鍵の種類に合う署名方式を返す。鍵が無ければ空（署名しない）。
func signatureMethod(key crypto.Signer) string {
	switch key.(type) {
	case *rsa.PrivateKey:
		return dsig.RSASHA256SignatureMethod
	case *ecdsa.PrivateKey:
		return dsig.ECDSASHA256SignatureMethod
	}
	return ""
}

// Metadata は学校の SP メタデータ（XML）を返す。IdP の設定より前に、学校の情報システム担当へ渡せる。
func (s *Service) Metadata(schoolID uint) ([]byte, error) {
	school, err := s.schools.FindByID(schoolID)
	if err != nil {
		return nil, err
	}
	if school == nil {
		return nil, ErrSchoolNotFound
	}
	return xml.MarshalIndent(s.baseSP(schoolID).Metadata(), "", "  ")
}

// accepts は今の状態で、その種類のログインを受け付けるか。
func accepts(cfg *models.SchoolSAMLConfig, test bool) bool {
	if cfg == nil {
		return false
	}
	switch cfg.Status {
	case models.SAMLStatusEnabled:
		return true
	case models.SAMLStatusTesting:
		return test
	}
	return false
}

// StartLogin は IdP のログイン画面の URL を返す。ログイン要求はサーバー側に預ける。
func (s *Service) StartLogin(ctx context.Context, req LoginRequest) (string, error) {
	cfg, err := s.configs.FindBySchoolID(ctx, req.SchoolID)
	if err != nil {
		return "", err
	}
	if !accepts(cfg, req.Test) {
		return "", ErrNotConfigured
	}
	sp, err := s.serviceProvider(cfg)
	if err != nil {
		return "", err
	}
	authnReq, err := sp.MakeAuthenticationRequest(sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		return "", err
	}
	req.RequestID = authnReq.ID
	payload, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	relayState, err := s.relay.Issue(ctx, payload, auth.OAuthBindHash(relayBind))
	if err != nil {
		return "", err
	}
	redirect, err := authnReq.Redirect(relayState, sp)
	if err != nil {
		return "", err
	}
	return redirect.String(), nil
}

// HandleACS は IdP からの POST を検証し、ログインする人の情報を返す。
// RelayState は一度しか使えないので、同じ応答をもう一度送られても通らない。
func (s *Service) HandleACS(ctx context.Context, r *http.Request, schoolID uint) (*ACSResult, error) {
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	raw, err := s.relay.Redeem(ctx, r.PostForm.Get("RelayState"), relayBind)
	if err != nil {
		return nil, ErrInvalidRelayState
	}
	var req LoginRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.SchoolID != schoolID || req.RequestID == "" {
		return nil, ErrInvalidRelayState
	}
	cfg, err := s.configs.FindBySchoolID(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if !accepts(cfg, req.Test) {
		return &ACSResult{Request: req}, ErrNotConfigured
	}
	school, err := s.schools.FindByID(schoolID)
	if err != nil {
		return nil, err
	}
	if school == nil {
		return &ACSResult{Request: req}, ErrSchoolNotFound
	}
	// ここから先の失敗は、テストログインなら結果の画面で理由を見せる（学校が分かっているため）
	result := &ACSResult{Request: req, School: school}
	sp, err := s.serviceProvider(cfg)
	if err != nil {
		return result, err
	}
	assertion, err := sp.ParseResponse(r, []string{req.RequestID})
	if err != nil {
		return result, privateError(err)
	}
	result.Attributes = AttributeNames(assertion)
	identity, err := ExtractIdentity(assertion, cfg)
	if err != nil {
		return result, err
	}
	result.Identity = identity
	return result, nil
}

// privateError は crewjam/saml の「Authentication failed」だけのエラーから、原因（ログ用）を取り出す。
// 原因は利用者には見せず、サーバーのログにだけ出す。
func privateError(err error) error {
	var ire *saml.InvalidResponseError
	if errors.As(err, &ire) && ire.PrivateErr != nil {
		return fmt.Errorf("saml response rejected: %w", ire.PrivateErr)
	}
	return fmt.Errorf("saml response rejected: %w", err)
}

// FindByEmail はメールアドレスのドメインから、SAML ログインを有効にしている学校を探す。無ければ nil。
func (s *Service) FindByEmail(ctx context.Context, email string) (*models.SchoolSAMLConfig, error) {
	domain := EmailDomainOf(email)
	if domain == "" {
		return nil, nil
	}
	cfgs, err := s.configs.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}
	for i := range cfgs {
		if AllowsDomain(&cfgs[i], domain) {
			return &cfgs[i], nil
		}
	}
	return nil, nil
}

// Config は学校の設定を返す。無ければ nil。
func (s *Service) Config(ctx context.Context, schoolID uint) (*models.SchoolSAMLConfig, error) {
	return s.configs.FindBySchoolID(ctx, schoolID)
}

// SaveConfig は設定を確かめてから保存する。
func (s *Service) SaveConfig(ctx context.Context, cfg *models.SchoolSAMLConfig) error {
	school, err := s.schools.FindByID(cfg.SchoolID)
	if err != nil {
		return err
	}
	if school == nil {
		return ErrSchoolNotFound
	}
	if err := ValidateConfig(cfg); err != nil {
		return err
	}
	if err := s.checkDomainsNotUsedByMicrosoft(ctx, cfg); err != nil {
		return err
	}
	return s.configs.Save(ctx, cfg)
}

// checkDomainsNotUsedByMicrosoft は許すドメインが、方式が Microsoft の学園のドメインと重ならないか確かめる。
// 方式が SAML の学園のドメインとは重なってよい（その学園の学校の SAML が振り分け先）。
func (s *Service) checkDomainsNotUsedByMicrosoft(ctx context.Context, cfg *models.SchoolSAMLConfig) error {
	domains := splitList(cfg.AllowedEmailDomains)
	if len(domains) == 0 {
		return nil
	}
	if s.orgs == nil {
		return errors.New("saml: organization lister is not configured")
	}
	orgs, err := s.orgs.ListWithLoginSettings(ctx)
	if err != nil {
		return err
	}
	for _, o := range orgs {
		if o.LoginMethod != models.OrgLoginMicrosoft {
			continue
		}
		orgDomains := o.EmailDomainList()
		for _, d := range domains {
			if slices.Contains(orgDomains, d) {
				return fmt.Errorf("%w: %s", ErrDomainUsedByMicrosoft, d)
			}
		}
	}
	return nil
}

// ValidationError は設定の誤り。管理画面にそのまま見せてよい文言を持つ。
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// ValidateConfig は保存してよい設定か確かめる。使わない（disabled）状態なら、途中の設定でも保存できる。
func ValidateConfig(cfg *models.SchoolSAMLConfig) error {
	switch cfg.Status {
	case models.SAMLStatusDisabled, models.SAMLStatusTesting, models.SAMLStatusEnabled:
	default:
		return &ValidationError{Msg: "状態は disabled・testing・enabled のどれかにしてください"}
	}
	if utf8.RuneCountInString(cfg.IdPDisplayName) > 100 {
		return &ValidationError{Msg: "IdP の名前は100文字までにしてください"}
	}
	if cfg.Status == models.SAMLStatusDisabled && cfg.IdPMetadataXML == "" {
		return nil
	}
	if _, err := ParseIdPMetadata(cfg.IdPMetadataXML); err != nil {
		return &ValidationError{Msg: err.Error()}
	}
	if cfg.Status != models.SAMLStatusDisabled && len(splitList(cfg.AllowedEmailDomains)) == 0 {
		return &ValidationError{Msg: "ログインを許すメールのドメインを1つ以上入れてください"}
	}
	return nil
}
