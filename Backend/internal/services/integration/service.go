// Package integration は学校向け外部 API（就職ポータルなどからの受け取り）の
// 認証情報の管理・トークン発行・認証を扱う（SOCAIAGENT-857）。
//
// 学校は認証情報からだけ決める。リクエストのパス・クエリ・本文の学校 ID は使わない。
// 秘密の値（client_secret / API キー / トークン）はログ・監査ログ・エラーに出さない。
package integration

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"Backend/domain/repository"
	"Backend/internal/models"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// TokenTTL はアクセストークンの有効期間。
	TokenTTL = 15 * time.Minute
	// TokenAudience は外部 API 用トークンの aud。学生 JWT とは鍵も aud も分ける。
	TokenAudience = "soc-integrations"

	clientIDPrefix = "ic_"
	// apiKeySeparator は API キー（client_id + 区切り + 秘密）の区切り。client_id にも秘密（16進）にも現れない。
	apiKeySeparator = "."
	maxNameLength   = 100
	// lastUsedInterval より短い間隔では最終利用日時を書き直さない（毎リクエストの UPDATE を避ける）。
	lastUsedInterval = time.Minute
	companyLookupMax = 20
)

// 権限（scope）。組み合わせて発行する。並びは表示順。
const (
	ScopeCompaniesRead       = "companies:read"
	ScopeExamReportsRead     = "exam_reports:read"
	ScopeExamReportsWrite    = "exam_reports:write"
	ScopeSelectionFlowsWrite = "selection_flows:write"
	ScopeJobPostingsWrite    = "job_postings:write"
)

// AllScopes は発行できる権限の一覧（表示順）。
var AllScopes = []string{
	ScopeCompaniesRead,
	ScopeExamReportsRead,
	ScopeExamReportsWrite,
	ScopeSelectionFlowsWrite,
	ScopeJobPostingsWrite,
}

var (
	// ErrUnauthorized は認証できない（無効・期限切れ・停止済み・種類違い）。理由は外に出さない。
	ErrUnauthorized = errors.New("integration: unauthorized")
	// ErrInvalidClient はトークン発行でクライアントを認証できない（RFC 6749 invalid_client）。
	ErrInvalidClient = errors.New("integration: invalid client")
	// ErrInvalidScope は要求した権限がクライアントに許されていない（RFC 6749 invalid_scope）。
	ErrInvalidScope = errors.New("integration: invalid scope")
	// ErrTokenUnavailable はトークンの署名鍵が未設定（fail-close で 503）。
	ErrTokenUnavailable = errors.New("integration: token signing key is not configured")
)

// ValidationError は発行時の入力不備。Message はそのまま利用者に見せてよい。
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// Repository は認証情報の永続化。
type Repository interface {
	Create(ctx context.Context, c *models.IntegrationClient) error
	FindByID(ctx context.Context, id uint) (*models.IntegrationClient, error)
	FindByClientID(ctx context.Context, clientID string) (*models.IntegrationClient, error)
	ListBySchoolIDs(ctx context.Context, schoolIDs []uint) ([]models.IntegrationClient, error)
	ListAll(ctx context.Context) ([]models.IntegrationClient, error)
	Revoke(ctx context.Context, id uint, at time.Time) (bool, error)
	TouchLastUsed(ctx context.Context, id uint, at time.Time) error
	LookupCompanies(ctx context.Context, corporateNumber, name string, limit int) ([]models.Company, error)
}

// Principal は認証済みの外部クライアント。SchoolID は DB の認証情報の行から決まる。
type Principal struct {
	ClientRowID uint
	ClientID    string
	SchoolID    uint
	Scopes      []string
}

// HasScope は権限を持つかを返す。
func (p *Principal) HasScope(scope string) bool {
	return p != nil && slices.Contains(p.Scopes, scope)
}

// Service は認証情報の管理・トークン発行・認証を行う。
type Service struct {
	repo        Repository
	tokenSecret []byte
	now         func() time.Time
}

// NewService は Service を作る。tokenSecret が空ならトークン発行と Bearer 認証は 503（fail-close）。
func NewService(repo Repository, tokenSecret string) *Service {
	return &Service{repo: repo, tokenSecret: []byte(tokenSecret), now: time.Now}
}

// IssueInput は発行の入力。
type IssueInput struct {
	SchoolID  uint
	Name      string
	Kind      string
	Scopes    []string
	CreatedBy uint
}

// Issued は発行結果。秘密の値はここでだけ返し、保存しない。
// OAuth は ClientSecret、API キーは APIKey が入る。
type Issued struct {
	Client       *models.IntegrationClient
	ClientSecret string
	APIKey       string
}

// Issue は認証情報を発行する。
func (s *Service) Issue(ctx context.Context, in IssueInput) (*Issued, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return nil, &ValidationError{Message: fmt.Sprintf("名前は1〜%d文字で入力してください", maxNameLength)}
	}
	if in.Kind != models.IntegrationClientKindOAuth && in.Kind != models.IntegrationClientKindAPIKey {
		return nil, &ValidationError{Message: "種類が不正です"}
	}
	scopes, err := normalizeScopes(in.Scopes)
	if err != nil {
		return nil, err
	}
	if in.SchoolID == 0 {
		return nil, &ValidationError{Message: "学校を選んでください"}
	}

	idRaw, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	client := &models.IntegrationClient{
		SchoolID:   in.SchoolID,
		Name:       name,
		Kind:       in.Kind,
		ClientID:   clientIDPrefix + idRaw,
		SecretHash: hashSecret(secret),
		Scopes:     strings.Join(scopes, " "),
		Status:     models.IntegrationClientStatusActive,
		CreatedBy:  in.CreatedBy,
	}
	if err := s.repo.Create(ctx, client); err != nil {
		return nil, err
	}
	out := &Issued{Client: client}
	if in.Kind == models.IntegrationClientKindAPIKey {
		out.APIKey = client.ClientID + apiKeySeparator + secret
	} else {
		out.ClientSecret = secret
	}
	return out, nil
}

// normalizeScopes は重複を除き、表示順に並べる。空・未知の権限は入力不備。
func normalizeScopes(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, &ValidationError{Message: "権限を1つ以上選んでください"}
	}
	for _, sc := range in {
		if !slices.Contains(AllScopes, sc) {
			return nil, &ValidationError{Message: "不明な権限があります"}
		}
	}
	out := make([]string, 0, len(in))
	for _, sc := range AllScopes {
		if slices.Contains(in, sc) {
			out = append(out, sc)
		}
	}
	return out, nil
}

// SplitScopes は保存形式（空白区切り）を配列にする。
func SplitScopes(s string) []string {
	return strings.Fields(s)
}

// Get は認証情報を1件返す。無ければ repository.ErrNotFound。
func (s *Service) Get(ctx context.Context, id uint) (*models.IntegrationClient, error) {
	return s.repo.FindByID(ctx, id)
}

// ListForSchools は指定校の認証情報を返す。schoolIDs が空なら空。
func (s *Service) ListForSchools(ctx context.Context, schoolIDs []uint) ([]models.IntegrationClient, error) {
	return s.repo.ListBySchoolIDs(ctx, schoolIDs)
}

// ListAll は全校の認証情報を返す（担当校の制限が無い管理者向け）。
func (s *Service) ListAll(ctx context.Context) ([]models.IntegrationClient, error) {
	return s.repo.ListAll(ctx)
}

// Revoke は認証情報を停止する。停止済みなら何もしない（changed=false）。
// 停止は即時に効く（Bearer・API キーとも毎リクエストで状態を確認する）。
func (s *Service) Revoke(ctx context.Context, id uint) (client *models.IntegrationClient, changed bool, err error) {
	changed, err = s.repo.Revoke(ctx, id, s.now())
	if err != nil {
		return nil, false, err
	}
	client, err = s.repo.FindByID(ctx, id)
	return client, changed, err
}

type tokenClaims struct {
	Scope string `json:"scope"`
	jwt.RegisteredClaims
}

// IssueToken は client credentials を検証し、アクセストークンを発行する。
// requestedScope が空ならクライアントの全権限を載せる。
func (s *Service) IssueToken(ctx context.Context, clientID, clientSecret, requestedScope string) (token string, scopes []string, err error) {
	if len(s.tokenSecret) == 0 {
		return "", nil, ErrTokenUnavailable
	}
	client, err := s.verifySecret(ctx, clientID, clientSecret, models.IntegrationClientKindOAuth)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return "", nil, ErrInvalidClient
		}
		return "", nil, err
	}
	allowed := SplitScopes(client.Scopes)
	scopes = allowed
	if requested := strings.Fields(requestedScope); len(requested) > 0 {
		for _, sc := range requested {
			if !slices.Contains(allowed, sc) {
				return "", nil, ErrInvalidScope
			}
		}
		scopes = requested
	}
	now := s.now()
	claims := tokenClaims{
		Scope: strings.Join(scopes, " "),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   client.ClientID,
			Audience:  jwt.ClaimStrings{TokenAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.tokenSecret)
	if err != nil {
		return "", nil, err
	}
	s.touch(ctx, client)
	return signed, scopes, nil
}

// AuthenticateBearer はアクセストークンを検証する。鍵・aud・期限に加え、
// クライアントの状態を毎回 DB で確認する（停止済みは期限内でも拒否）。
// 権限はトークンの scope とクライアントの現在の権限の共通部分。
func (s *Service) AuthenticateBearer(ctx context.Context, token string) (*Principal, error) {
	if len(s.tokenSecret) == 0 {
		return nil, ErrTokenUnavailable
	}
	var claims tokenClaims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return s.tokenSecret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(TokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil || claims.Subject == "" {
		return nil, ErrUnauthorized
	}
	client, err := s.activeClient(ctx, claims.Subject, models.IntegrationClientKindOAuth)
	if err != nil {
		return nil, err
	}
	current := SplitScopes(client.Scopes)
	var scopes []string
	for _, sc := range strings.Fields(claims.Scope) {
		if slices.Contains(current, sc) {
			scopes = append(scopes, sc)
		}
	}
	s.touch(ctx, client)
	return &Principal{ClientRowID: client.ID, ClientID: client.ClientID, SchoolID: client.SchoolID, Scopes: scopes}, nil
}

// AuthenticateAPIKey は固定 API キー（client_id + "." + 秘密）を検証する。
func (s *Service) AuthenticateAPIKey(ctx context.Context, key string) (*Principal, error) {
	clientID, secret, ok := strings.Cut(key, apiKeySeparator)
	if !ok {
		return nil, ErrUnauthorized
	}
	client, err := s.verifySecret(ctx, clientID, secret, models.IntegrationClientKindAPIKey)
	if err != nil {
		return nil, err
	}
	s.touch(ctx, client)
	return &Principal{ClientRowID: client.ID, ClientID: client.ClientID, SchoolID: client.SchoolID, Scopes: SplitScopes(client.Scopes)}, nil
}

// verifySecret は有効な指定種類のクライアントを引き、秘密を定数時間で照合する。
func (s *Service) verifySecret(ctx context.Context, clientID, secret, kind string) (*models.IntegrationClient, error) {
	if clientID == "" || secret == "" {
		return nil, ErrUnauthorized
	}
	client, err := s.activeClient(ctx, clientID, kind)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(client.SecretHash)) != 1 {
		return nil, ErrUnauthorized
	}
	return client, nil
}

// activeClient は有効な指定種類のクライアントを返す。無い・停止済み・種類違いは ErrUnauthorized。
func (s *Service) activeClient(ctx context.Context, clientID, kind string) (*models.IntegrationClient, error) {
	client, err := s.repo.FindByClientID(ctx, clientID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if client.Status != models.IntegrationClientStatusActive || client.Kind != kind {
		return nil, ErrUnauthorized
	}
	return client, nil
}

// touch は最終利用日時を更新する。失敗しても認証は通す（記録だけの用途）。
func (s *Service) touch(ctx context.Context, client *models.IntegrationClient) {
	now := s.now()
	if client.LastUsedAt != nil && now.Sub(*client.LastUsedAt) < lastUsedInterval {
		return
	}
	if err := s.repo.TouchLastUsed(ctx, client.ID, now); err != nil {
		log.Printf("[integration] last_used_at update failed client_row_id=%d: %v", client.ID, err)
	}
}

// LookupCompanies は会社を法人番号（優先）か社名の完全一致で引く。
func (s *Service) LookupCompanies(ctx context.Context, corporateNumber, name string) ([]models.Company, error) {
	return s.repo.LookupCompanies(ctx, corporateNumber, name, companyLookupMax)
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type principalKey struct{}

// WithPrincipal は認証済みクライアントをコンテキストへ載せる。
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom はコンテキストから認証済みクライアントを取り出す。
func PrincipalFrom(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	return p, ok && p != nil
}
