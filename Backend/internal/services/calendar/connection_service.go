package calendar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Backend/internal/crypto"
	"Backend/internal/middleware"
	"Backend/internal/models"

	"golang.org/x/oauth2"
)

// companyStatePrefix は企業の連携の state のペイロードの先頭。
// 学生の連携と同じコールバック（/api/google-calendar/callback）を使うので、これで区別する。
// 学生の state のペイロードは数字だけ（user_id）なので重ならない。
const companyStatePrefix = "company:"

// stateTTL は連携を始めてからコールバックまでの期限。署名付き state の期限（10分）と揃える。
const stateTTL = 10 * time.Minute

var (
	// ErrUnsupportedProvider は未対応のプロバイダ（Microsoft は第2段）。
	ErrUnsupportedProvider = errors.New("calendar: unsupported provider")
	// ErrNotConfigured は暗号化の鍵か OAuth のクライアントが未設定。
	ErrNotConfigured = errors.New("calendar: not configured")
	// ErrInvalidState は state の署名・期限・使い回し・本人の不一致。
	ErrInvalidState = errors.New("calendar: invalid state")
	// ErrAuthDenied は同意画面で拒否された（認可コードが無い）。
	ErrAuthDenied = errors.New("calendar: authorization denied")
	// ErrNoRefreshToken は refresh token が返らなかった。
	ErrNoRefreshToken = errors.New("calendar: refresh token not returned")
)

// IsCompanyStatePayload は state（またはそのペイロード）が企業の連携のものか。署名は見ない。
func IsCompanyStatePayload(payload string) bool {
	return strings.HasPrefix(payload, companyStatePrefix)
}

// ProviderNames は画面に出す順のプロバイダ。
var ProviderNames = []string{models.CalendarProviderGoogle, models.CalendarProviderMicrosoft}

// ConnectionStore は連携と state の永続化（*repositories.CalendarConnectionRepository が満たす）。
type ConnectionStore interface {
	CreateOAuthState(ctx context.Context, st *models.CalendarOAuthState) error
	ConsumeOAuthState(ctx context.Context, stateHash string, now time.Time) (*models.CalendarOAuthState, error)
	SaveConnection(ctx context.Context, companyUserID uint, provider, encryptedRefreshToken, scopes string, now time.Time) error
	FindConnection(ctx context.Context, companyUserID uint, provider string) (*models.CalendarConnection, error)
	RevokeConnection(ctx context.Context, companyUserID uint, provider string, now time.Time) error
}

// companyUserFinder はコールバックの時点でアカウントが無効化されていないかを見る。
type companyUserFinder interface {
	FindByID(id uint) (*models.CompanyUser, error)
}

// ConnectionService は面接官のカレンダー連携（開始・コールバック・状態・解除）。
type ConnectionService struct {
	store     ConnectionStore
	users     companyUserFinder
	providers map[string]Provider
	encKey    string
	now       func() time.Time
}

// NewConnectionService は連携のサービスを作る。encKey は TOKEN_ENCRYPTION_KEY。空なら連携を開始しない。
func NewConnectionService(store ConnectionStore, users companyUserFinder, providers map[string]Provider, encKey string) *ConnectionService {
	return &ConnectionService{store: store, users: users, providers: providers, encKey: encKey, now: time.Now}
}

func hashState(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// Start は連携を始め、同意画面の URL を返す。
func (s *ConnectionService) Start(ctx context.Context, companyUserID uint, provider string) (string, error) {
	p, ok := s.providers[provider]
	if !ok {
		return "", ErrUnsupportedProvider
	}
	if s.encKey == "" {
		return "", ErrNotConfigured
	}
	state, err := middleware.GenerateSignedState(companyStatePrefix + strconv.FormatUint(uint64(companyUserID), 10))
	if err != nil {
		return "", fmt.Errorf("state の生成に失敗: %w", err)
	}
	verifier := oauth2.GenerateVerifier()
	encVerifier, err := crypto.EncryptToken(verifier, s.encKey)
	if err != nil {
		return "", err
	}
	now := s.now()
	if err := s.store.CreateOAuthState(ctx, &models.CalendarOAuthState{
		StateHash:             hashState(state),
		CompanyUserID:         companyUserID,
		Provider:              provider,
		EncryptedCodeVerifier: encVerifier,
		ExpiresAt:             now.Add(stateTTL),
		CreatedAt:             now,
	}); err != nil {
		return "", fmt.Errorf("state の保存に失敗: %w", err)
	}
	return p.AuthURL(state, verifier), nil
}

// HandleCallback はコールバックの state を検証し、認可コードを交換して連携を保存する。
// state は署名・期限を見たうえで、DB の行を使用済みにできたときだけ通す（使い捨て）。
// 拒否されて code が無いときも state は使用済みにする。
func (s *ConnectionService) HandleCallback(ctx context.Context, state, code string) error {
	payload, ok := middleware.VerifySignedState(state)
	if !ok || !IsCompanyStatePayload(payload) {
		return ErrInvalidState
	}
	uid64, err := strconv.ParseUint(strings.TrimPrefix(payload, companyStatePrefix), 10, 64)
	if err != nil || uid64 == 0 {
		return ErrInvalidState
	}
	companyUserID := uint(uid64)
	now := s.now()
	st, err := s.store.ConsumeOAuthState(ctx, hashState(state), now)
	if err != nil {
		return fmt.Errorf("state の取り出しに失敗: %w", err)
	}
	if st == nil || st.CompanyUserID != companyUserID {
		return ErrInvalidState
	}
	if code == "" {
		return ErrAuthDenied
	}
	p, ok := s.providers[st.Provider]
	if !ok {
		return ErrUnsupportedProvider
	}
	user, err := s.users.FindByID(companyUserID)
	if err != nil {
		return fmt.Errorf("企業ユーザーの取得に失敗: %w", err)
	}
	if user == nil || user.Disabled() {
		return ErrInvalidState
	}
	verifier, err := crypto.DecryptToken(st.EncryptedCodeVerifier, s.encKey)
	if err != nil {
		return fmt.Errorf("code_verifier の復号に失敗: %w", err)
	}
	grant, err := p.Exchange(ctx, code, verifier)
	if err != nil {
		return err
	}
	if grant.RefreshToken == "" {
		return ErrNoRefreshToken
	}
	enc, err := crypto.EncryptToken(grant.RefreshToken, s.encKey)
	if err != nil {
		return err
	}
	return s.store.SaveConnection(ctx, companyUserID, st.Provider, enc, strings.Join(grant.Scopes, " "), now)
}

// ConnectionStatus は画面に出す連携の状態。
type ConnectionStatus struct {
	Provider string `json:"provider"`
	// Available はこの環境で連携できるか（Microsoft は未対応なので false）。
	Available   bool       `json:"available"`
	Connected   bool       `json:"connected"`
	ConnectedAt *time.Time `json:"connected_at,omitempty"`
}

// Status は面接官本人の連携の状態をプロバイダごとに返す。
func (s *ConnectionService) Status(ctx context.Context, companyUserID uint) ([]ConnectionStatus, error) {
	out := make([]ConnectionStatus, 0, len(ProviderNames))
	for _, name := range ProviderNames {
		st := ConnectionStatus{Provider: name}
		if _, ok := s.providers[name]; ok {
			st.Available = s.encKey != ""
			conn, err := s.store.FindConnection(ctx, companyUserID, name)
			if err != nil {
				return nil, err
			}
			if conn.Active() {
				st.Connected = true
				st.ConnectedAt = conn.ConnectedAt
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// Disconnect は連携を解除し、保存していた refresh token を消す。
func (s *ConnectionService) Disconnect(ctx context.Context, companyUserID uint, provider string) error {
	if _, ok := s.providers[provider]; !ok {
		return ErrUnsupportedProvider
	}
	return s.store.RevokeConnection(ctx, companyUserID, provider, s.now())
}
