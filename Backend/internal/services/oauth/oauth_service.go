package oauth

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/auth"
	"Backend/internal/services/github"
	"Backend/internal/services/refreshtoken"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"golang.org/x/oauth2"
)

type OAuthService struct {
	userRepo      repository.UserRepository
	oauthConfig   *config.OAuthConfig
	githubService *github.GitHubService
	refreshTokens *refreshtoken.RefreshTokenService
}

// SetRefreshTokenService はリフレッシュトークン管理サービスを注入する (#616)
func (s *OAuthService) SetRefreshTokenService(rts *refreshtoken.RefreshTokenService) {
	s.refreshTokens = rts
}

// issueRefreshToken はリフレッシュトークンを発行する（サービス未注入時は空文字を返す）
func (s *OAuthService) issueRefreshToken(userID uint) string {
	if s.refreshTokens == nil {
		return ""
	}
	token, err := s.refreshTokens.Issue(userID)
	if err != nil {
		log.Printf("refresh token issue failed user_id=%d error=%v", userID, err)
		return ""
	}
	return token
}

func NewOAuthService(userRepo repository.UserRepository, oauthConfig *config.OAuthConfig, githubService *github.GitHubService) *OAuthService {
	return &OAuthService{
		userRepo:      userRepo,
		oauthConfig:   oauthConfig,
		githubService: githubService,
	}
}

// GoogleUserInfo Google APIから取得するユーザー情報
type GoogleUserInfo struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// GitHubUserInfo GitHub APIから取得するユーザー情報
type GitHubUserInfo struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

// GitHubEmail GitHub APIから取得するメールアドレス情報
type GitHubEmail struct {
	Email      string `json:"email"`
	Primary    bool   `json:"primary"`
	Verified   bool   `json:"verified"`
	Visibility string `json:"visibility"`
}

// maxDiscardBodyBytes は、2xx 以外の応答で本文を読み捨てるときの上限。
// 読み切ると接続を再利用できるが、プロバイダが巨大な本文を返しても読み続けないよう上限を設ける。
// 上限を超える本文は読み切らないので、その応答の接続は再利用されない（失敗時だけなので許容する）。
const maxDiscardBodyBytes = 64 << 10

// checkProviderStatus は、プロバイダの応答が 2xx でなければ本文を読み捨ててエラーを返す (#2154)。
// エラー応答の本文でも、確認済みユーザーの形をしていればユーザーが作られてしまうため、JSON を読む前に拒否する。
// 本文はトークンなどを含みうるので、エラーメッセージにはステータスコードだけを入れる。
func checkProviderStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardBodyBytes))
	return fmt.Errorf("unexpected status %d", resp.StatusCode)
}

// exchangeError は、トークン交換の失敗をエラーにする（#2225）。
//
// oauth2 の RetrieveError は、応答に error フィールドが無いと本文全体を Error() に含めるため、
// そのまま %w で包むとサーバーログに本文が出る。プロバイダの応答本文はログに出さない方針（#2154）に揃え、
// ステータスとエラーコードだけを入れる。RetrieveError 以外（通信の失敗など）は本文を持たないので、そのまま包む。
func exchangeError(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		status := 0
		if re.Response != nil {
			status = re.Response.StatusCode
		}
		if re.ErrorCode != "" {
			// エラーコードもプロバイダの応答の一部なので、%q で引用し（改行などの制御文字で偽のログ行を作らせない）、
			// 長さも切る（巨大な値でログを埋めさせない）。エラーコードは本来 invalid_grant のような短い語（#2230 のレビュー）
			return fmt.Errorf("failed to exchange token: unexpected status %d (%q)", status, truncateRunes(re.ErrorCode, maxErrorCodeRunes))
		}
		return fmt.Errorf("failed to exchange token: unexpected status %d", status)
	}
	return fmt.Errorf("failed to exchange token: %w", err)
}

// maxErrorCodeRunes は、トークン交換のエラーコードとしてエラーに入れる最大の文字数。
// RFC 6749 のエラーコードは invalid_grant などの短い語なので、これを超える部分は切る。
const maxErrorCodeRunes = 64

// truncateRunes は s を最大 n 文字（ルーン）に切る。UTF-8 の途中では切らない。
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// GetGoogleAuthURL Google OAuth認証URLを取得
func (s *OAuthService) GetGoogleAuthURL(state string) string {
	return s.oauthConfig.Google.AuthCodeURL(state, oauth2.AccessTypeOffline)
}

// GetGitHubAuthURL GitHub OAuth認証URLを取得
func (s *OAuthService) GetGitHubAuthURL(state string) string {
	return s.oauthConfig.GitHub.AuthCodeURL(state)
}

// HandleGoogleCallback Google OAuth認証後のコールバック処理
// tenantOrgID はHostサブドメインから解決された組織ID（0の場合はテナント制約なし）。
func (s *OAuthService) HandleGoogleCallback(ctx context.Context, code string, tenantOrgID uint) (*auth.AuthResponse, error) {
	token, err := s.oauthConfig.Google.Exchange(ctx, code)
	if err != nil {
		return nil, exchangeError(err)
	}

	// ユーザー情報取得
	client := s.oauthConfig.Google.Client(ctx, token)
	resp, err := client.Get("https://www.googleapis.com/oauth2/v2/userinfo")
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}
	defer resp.Body.Close()
	if err := checkProviderStatus(resp); err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var userInfo GoogleUserInfo
	if err := json.Unmarshal(body, &userInfo); err != nil {
		return nil, fmt.Errorf("failed to unmarshal user info: %w", err)
	}

	if !userInfo.VerifiedEmail {
		return nil, errors.New("email not verified")
	}
	// id が無いと、別々の Google アカウントが同じ空の OAuthID に紐付いてしまう（#2225）。
	// 照合・保存にも、検査と同じ前後の空白を除いた値を使う（検査と保存で値が食い違わないように。#2230 のレビュー）
	userInfo.ID = strings.TrimSpace(userInfo.ID)
	if userInfo.ID == "" {
		return nil, errors.New("failed to get user info: missing user id")
	}

	// 既存ユーザーチェック（OAuth）
	user, err := s.userRepo.GetUserByOAuth("google", userInfo.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by oauth: %w", err)
	}

	// 既存ユーザーがいない場合は新規作成
	if user == nil {
		// メールアドレスで既存ユーザーチェック
		existingUser, err := s.userRepo.GetUserByEmail(userInfo.Email)
		if err != nil {
			return nil, fmt.Errorf("failed to check existing user: %w", err)
		}

		if existingUser != nil {
			if tenantOrgID != 0 && !existingUser.IsAdmin && existingUser.OrganizationID != tenantOrgID {
				return nil, errors.New("tenant mismatch")
			}
			// 既存ユーザーにOAuth情報を紐付け
			existingUser.OAuthProvider = "google"
			existingUser.OAuthID = userInfo.ID
			existingUser.AvatarURL = userInfo.Picture
			if existingUser.Name == "" {
				existingUser.Name = userInfo.Name
			}
			if err := s.userRepo.UpdateUser(existingUser); err != nil {
				return nil, fmt.Errorf("failed to update user: %w", err)
			}
			user = existingUser
		} else {
			// 新規ユーザー作成
			user = &models.User{
				Email:          userInfo.Email,
				Name:           userInfo.Name,
				OAuthProvider:  "google",
				OAuthID:        userInfo.ID,
				AvatarURL:      userInfo.Picture,
				IsGuest:        false,
				TargetLevel:    "未設定",
				SchoolName:     config.SchoolName(),
				IsAdmin:        false,
				OrganizationID: tenantOrgID,
			}
			if err := s.userRepo.CreateUser(user); err != nil {
				return nil, fmt.Errorf("failed to create user: %w", err)
			}
		}
	} else if tenantOrgID != 0 && !user.IsAdmin && user.OrganizationID != tenantOrgID {
		return nil, errors.New("tenant mismatch")
	}

	authResp := &auth.AuthResponse{
		UserID:                   user.ID,
		Email:                    user.Email,
		Name:                     user.Name,
		IsGuest:                  user.IsGuest,
		TargetLevel:              user.TargetLevel,
		SchoolName:               user.SchoolName,
		IsAdmin:                  user.IsAdmin,
		IsStaff:                  user.HasStaffRole(),
		CertificationsAcquired:   user.CertificationsAcquired,
		CertificationsInProgress: user.CertificationsInProgress,
		AvatarURL:                user.AvatarURL,
		OAuthProvider:            "google",
	}
	if userSecret := config.UserSecret(); userSecret != "" {
		authResp.UserToken = middleware.GenerateUserToken(user.ID, user.Email, userSecret)
		authResp.RefreshToken = s.issueRefreshToken(user.ID)
	}
	// 管理者・職員には管理者トークンを発行する（GitHub 側と揃える）。
	// これが無いと Google ログインの管理者/職員は X-Admin-Token が空のまま
	// 全管理APIが403になり、職員は /admin へ遷移しても何も操作できない。
	if user.CanAccessAdminArea() {
		if adminSecret := config.AdminSecret(); adminSecret != "" {
			authResp.Token = middleware.GenerateAdminToken(user.ID, user.Email, adminSecret)
		}
	}
	return authResp, nil
}

// HandleGitHubCallback GitHub OAuth認証後のコールバック処理
// tenantOrgID はHostサブドメインから解決された組織ID（0の場合はテナント制約なし）。
func (s *OAuthService) HandleGitHubCallback(ctx context.Context, code string, tenantOrgID uint) (*auth.AuthResponse, error) {
	token, err := s.oauthConfig.GitHub.Exchange(ctx, code)
	if err != nil {
		return nil, exchangeError(err)
	}

	// ユーザー情報取得
	client := s.oauthConfig.GitHub.Client(ctx, token)
	resp, err := client.Get("https://api.github.com/user")
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}
	defer resp.Body.Close()
	if err := checkProviderStatus(resp); err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var userInfo GitHubUserInfo
	if err := json.Unmarshal(body, &userInfo); err != nil {
		return nil, fmt.Errorf("failed to unmarshal user info: %w", err)
	}
	// id が無い（0）と、別々の GitHub アカウントが同じ "0" に紐付いてしまう（#2225）。
	// メール一覧を取りに行く前に弾く。
	if userInfo.ID <= 0 {
		return nil, errors.New("failed to get user info: missing user id")
	}

	// メールアドレスが公開されていない場合は別途取得
	email := userInfo.Email
	if email == "" {
		email, err = s.getGitHubPrimaryEmail(ctx, client)
		if err != nil {
			return nil, fmt.Errorf("failed to get email: %w", err)
		}
	}

	if email == "" {
		return nil, errors.New("email not found")
	}

	// 既存ユーザーチェック（OAuth）
	oauthID := fmt.Sprintf("%d", userInfo.ID)
	user, err := s.userRepo.GetUserByOAuth("github", oauthID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by oauth: %w", err)
	}

	// 既存ユーザーがいない場合は新規作成
	if user == nil {
		// メールアドレスで既存ユーザーチェック
		existingUser, err := s.userRepo.GetUserByEmail(email)
		if err != nil {
			return nil, fmt.Errorf("failed to check existing user: %w", err)
		}

		if existingUser != nil {
			if tenantOrgID != 0 && !existingUser.IsAdmin && existingUser.OrganizationID != tenantOrgID {
				return nil, errors.New("tenant mismatch")
			}
			// 既存ユーザーにOAuth情報を紐付け
			existingUser.OAuthProvider = "github"
			existingUser.OAuthID = oauthID
			existingUser.AvatarURL = userInfo.AvatarURL
			if existingUser.Name == "" {
				name := userInfo.Name
				if name == "" {
					name = userInfo.Login
				}
				existingUser.Name = name
			}
			if err := s.userRepo.UpdateUser(existingUser); err != nil {
				return nil, fmt.Errorf("failed to update user: %w", err)
			}
			user = existingUser
		} else {
			// 新規ユーザー作成
			name := userInfo.Name
			if name == "" {
				name = userInfo.Login
			}
			user = &models.User{
				Email:          email,
				Name:           name,
				OAuthProvider:  "github",
				OAuthID:        oauthID,
				AvatarURL:      userInfo.AvatarURL,
				IsGuest:        false,
				TargetLevel:    "未設定",
				SchoolName:     config.SchoolName(),
				IsAdmin:        false,
				OrganizationID: tenantOrgID,
			}
			if err := s.userRepo.CreateUser(user); err != nil {
				return nil, fmt.Errorf("failed to create user: %w", err)
			}
		}
	} else if tenantOrgID != 0 && !user.IsAdmin && user.OrganizationID != tenantOrgID {
		return nil, errors.New("tenant mismatch")
	}

	// アクセストークン保存 & 非同期データ同期
	if s.githubService != nil {
		accessToken := token.AccessToken
		// 保存に失敗したら GitHub 連携できないままログインさせない（本番で鍵未設定など、設定漏れを利用者に見せる）
		if err := s.githubService.StoreAccessToken(user.ID, userInfo.Login, accessToken); err != nil {
			log.Printf("[OAuthService] failed to store github access token for user %d: %v\n", user.ID, err)
			return nil, fmt.Errorf("failed to store github access token: %w", err)
		}
		s.githubService.TriggerAsyncSync(user.ID, false)
	}

	authResp := &auth.AuthResponse{
		UserID:                   user.ID,
		Email:                    user.Email,
		Name:                     user.Name,
		IsGuest:                  user.IsGuest,
		TargetLevel:              user.TargetLevel,
		SchoolName:               user.SchoolName,
		IsAdmin:                  user.IsAdmin,
		IsStaff:                  user.HasStaffRole(),
		CertificationsAcquired:   user.CertificationsAcquired,
		CertificationsInProgress: user.CertificationsInProgress,
		AvatarURL:                user.AvatarURL,
		OAuthProvider:            "github",
	}
	if userSecret := config.UserSecret(); userSecret != "" {
		authResp.UserToken = middleware.GenerateUserToken(user.ID, user.Email, userSecret)
		authResp.RefreshToken = s.issueRefreshToken(user.ID)
	}
	if user.CanAccessAdminArea() {
		if adminSecret := config.AdminSecret(); adminSecret != "" {
			authResp.Token = middleware.GenerateAdminToken(user.ID, user.Email, adminSecret)
		}
	}
	return authResp, nil
}

// getGitHubPrimaryEmail GitHubのプライマリメールアドレスを取得
func (s *OAuthService) getGitHubPrimaryEmail(ctx context.Context, client *http.Client) (string, error) {
	resp, err := client.Get("https://api.github.com/user/emails")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := checkProviderStatus(resp); err != nil {
		return "", err
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var emails []GitHubEmail
	if err := json.Unmarshal(body, &emails); err != nil {
		return "", err
	}

	// プライマリかつ検証済みのメールアドレスを探す
	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email, nil
		}
	}

	// プライマリがない場合は検証済みの最初のメールアドレス
	for _, e := range emails {
		if e.Verified {
			return e.Email, nil
		}
	}

	return "", errors.New("no verified email found")
}
