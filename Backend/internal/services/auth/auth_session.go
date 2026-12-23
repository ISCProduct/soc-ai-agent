package auth

import (
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/tenantbinding"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"time"

	"golang.org/x/crypto/bcrypt"

	"Backend/internal/safego"
)

// Login はメール・パスワードでログインする。
// tenantOrgID はHostサブドメインから解決された組織ID（0の場合はテナント制約なし）。
// 学園のサブドメインへの受け渡し（SOCAIAGENT-988）のときは、認証情報と *tenantbinding.RedirectError を両方返す。
func (s *AuthService) Login(req LoginRequest, tenantOrgID uint) (*AuthResponse, error) {
	// バリデーション
	if req.Email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}

	// ユーザー取得
	user, err := s.userRepo.GetUserByEmail(req.Email)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	if user == nil {
		return nil, errors.New("invalid email or password")
	}
	if user.IsWithdrawn() {
		return nil, errors.New("account has been withdrawn")
	}

	// ゲストユーザーはログイン不可
	if user.IsGuest {
		return nil, errors.New("guest users cannot login")
	}

	// パスワード検証
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		return nil, errors.New("invalid email or password")
	}

	// 学園の判別（SOCAIAGENT-988）。パスワードを確かめたあとに行い、別の学園のサブドメインなら拒否、
	// 学園の利用者がこのホストの学園でなければセッションを出さずに学園のサブドメインへ移す。
	// 既定組織にいる確認済みのメールの利用者は、ドメインの学園へここで移す。
	// 受け渡しの照合値（handoff_bind）があれば、学園のサブドメインへの案内（Mismatch=false）でも残りのチェックを
	// 通常どおり通し、認証情報をエラーと一緒に返す。コントローラがそれを学園で交換する使い捨てコードにする。
	var handoff error
	if err := s.binder.ForExisting(context.Background(), user, user.EmailVerifiedAt != nil, tenantOrgID); err != nil {
		if req.HandoffBind == "" || !tenantbinding.IsHandoff(err) {
			return nil, err
		}
		handoff = err
	}

	// コストが古い場合は再ハッシュ（#328: bcryptCost=12 への移行）
	if cost, err := bcrypt.Cost([]byte(user.Password)); err == nil && cost < bcryptCost {
		if rehashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost); err == nil {
			previous := user.Password
			user.Password = string(rehashed)
			// パスワードは正しいのでログインは続ける。保存できなくても古いハッシュのまま残るだけで、
			// 次回のログインでもう一度再ハッシュされる。失敗はログで分かるようにする（#2002）。
			// 失敗時はメモリ上も元のハッシュに戻す。戻さないと、後の最終ログイン更新で新しいハッシュが
			// 保存され、「保存に失敗した」というログと実際の状態がずれる（#2141 のレビュー）
			// ハッシュの列だけを、読んだときのハッシュのままの行に限って替える（SOCAIAGENT-968）。
			// 読んだ後にパスワードが変わっていれば替えない（新しいパスワードを古いもので戻さない）。
			if saved, err := s.userRepo.UpdatePasswordHash(context.Background(), user.ID, previous, user.Password); err != nil {
				user.Password = previous
				log.Printf("[AuthService] failed to save rehashed password user_id=%d: %v", user.ID, err)
			} else if !saved {
				// 読んだ後にハッシュが替わった。同じ利用者の同時のログイン（二重送信・2台の端末）が先に再ハッシュを
				// 保存したか、パスワードが替わった（再設定の確定）。読み直して、入力のパスワードを今のハッシュで確かめ直し、
				// 合えばそのハッシュで最終ログインを確定する（同時のログインを 401 にしない）。合わなければ拒否する
				// （再設定の確定後に、古いパスワードで確かめたログインへトークンを出さない）。
				current, err := s.userRepo.GetUserByID(user.ID)
				if err != nil {
					return nil, err
				}
				if current == nil || bcrypt.CompareHashAndPassword([]byte(current.Password), []byte(req.Password)) != nil {
					return nil, errors.New("invalid email or password")
				}
				user.Password = current.Password
			}
		}
	}

	isOAuth := user.OAuthProvider != ""
	emailVerified := user.EmailVerifiedAt != nil
	requiresReVerification := false

	if !isOAuth {
		// メール認証チェック
		if !emailVerified {
			return nil, errors.New("email_not_verified")
		}

		// 本人と最後に確かめてから 10 日以上空いた → 再認証
		if confirmed := lastConfirmedAt(user); confirmed != nil && time.Since(*confirmed) > config.ReVerificationInactiveDuration {
			tokenBytes := make([]byte, 24)
			if _, err := rand.Read(tokenBytes); err != nil {
				return nil, fmt.Errorf("failed to generate re-verification token: %w", err)
			}
			user.EmailVerificationToken = base64.URLEncoding.EncodeToString(tokenBytes)
			reVerExpires := time.Now().Add(24 * time.Hour)
			user.EmailVerificationExpires = &reVerExpires
			user.EmailVerifiedAt = nil
			// トークンを保存できないままメールを送ると、届いたリンクが使えない（DB にトークンが無い）。
			// 次のログインでも同じことが起きて抜け出せないので、メールは送らずにエラーを返す（#2002）
			saved, err := s.userRepo.RequireEmailReVerification(context.Background(), user.ID, user.EmailVerificationToken, reVerExpires)
			if err != nil {
				return nil, fmt.Errorf("failed to save re-verification token: %w", err)
			}
			if !saved {
				// 読んだ後に退会した。退会した行へトークンを書かず、メールも送らない
				return nil, errors.New("invalid email or password")
			}
			appURL := config.AppURL()
			if s.jobs != nil {
				if err := s.jobs.EnqueueEmailReVerification(user.ID, user.EmailVerificationToken); err != nil {
					log.Printf("[AuthService] enqueue re-verification email failed, fallback goroutine: %v", err)
					// メール送信は投げっぱなし。panic でプロセスを落とさない(#1446)。
					safego.Go(func() {
						if err := s.emailService.SendReVerificationEmail(user, user.EmailVerificationToken, appURL); err != nil {
							log.Printf("[AuthService] re-verification email send failed: %v", err)
						}
					})
				}
			} else {
				safego.Go(func() {
					if err := s.emailService.SendReVerificationEmail(user, user.EmailVerificationToken, appURL); err != nil {
						log.Printf("[AuthService] re-verification email send failed: %v", err)
					}
				})
			}
			requiresReVerification = true
			return nil, errors.New("re_verification_required")
		}
	}

	// 最終ログイン更新
	now := time.Now()
	user.LastLoginAt = &now
	// 最終ログイン時刻だけを、確かめたパスワードのハッシュのまま・未退会の行に限って書く（SOCAIAGENT-968）。
	// トークンを出す直前に行う。読んだ後にパスワードが替わった（再設定の確定）・退会したなら、
	// 古いパスワードで確かめたログインにトークンを出さない。
	touched, err := s.userRepo.TouchLastLogin(context.Background(), user.ID, user.Password, now)
	if err != nil {
		return nil, err
	}
	if !touched {
		return nil, errors.New("invalid email or password")
	}

	resp := &AuthResponse{
		UserID:                   user.ID,
		Email:                    user.Email,
		Name:                     user.Name,
		IsGuest:                  user.IsGuest,
		TargetLevel:              user.TargetLevel,
		SchoolName:               user.SchoolName,
		IsAdmin:                  user.IsAdmin,
		CertificationsAcquired:   user.CertificationsAcquired,
		CertificationsInProgress: user.CertificationsInProgress,
		AvatarURL:                user.AvatarURL,
		EmailVerified:            emailVerified,
		RequiresReVerification:   requiresReVerification,
	}
	s.attachAuthTokens(resp, user, true)
	return resp, handoff
}

// CreateGuestUser ゲストユーザー作成
// tenantOrgID はHostサブドメインから解決された組織ID（0の場合はデフォルト組織へ所属）。
func (s *AuthService) CreateGuestUser(tenantOrgID uint) (*AuthResponse, error) {
	// ランダムなゲストID生成
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return nil, fmt.Errorf("failed to generate random ID: %w", err)
	}
	guestID := base64.URLEncoding.EncodeToString(randomBytes)

	user := &models.User{
		Email:          fmt.Sprintf("guest_%s@%s", guestID, config.GuestEmailDomain()),
		Password:       "", // ゲストユーザーはパスワード不要
		Name:           fmt.Sprintf("Guest_%s", guestID[:8]),
		IsGuest:        true,
		TargetLevel:    "未設定",
		SchoolName:     config.SchoolName(),
		OrganizationID: tenantOrgID,
	}

	if err := s.userRepo.CreateUser(user); err != nil {
		return nil, fmt.Errorf("failed to create guest user: %w", err)
	}

	resp := &AuthResponse{
		UserID:                   user.ID,
		Email:                    user.Email,
		Name:                     user.Name,
		IsGuest:                  user.IsGuest,
		TargetLevel:              user.TargetLevel,
		SchoolName:               user.SchoolName,
		IsAdmin:                  user.IsAdmin,
		CertificationsAcquired:   user.CertificationsAcquired,
		CertificationsInProgress: user.CertificationsInProgress,
		AvatarURL:                user.AvatarURL,
	}
	s.attachAuthTokens(resp, user, true)
	return resp, nil
}

// RefreshSession はリフレッシュトークンをローテーションし、新しいトークンペアを返す (#616)
func (s *AuthService) RefreshSession(refreshToken string) (*AuthResponse, error) {
	if s.refreshTokens == nil {
		return nil, errors.New("refresh token service not configured")
	}
	userSecret := config.UserSecret()
	if userSecret == "" {
		return nil, errors.New("USER_SECRET is not configured")
	}

	userID, newRefreshToken, err := s.refreshTokens.Rotate(refreshToken)
	if err != nil {
		return nil, err
	}

	user, err := s.userRepo.GetUserByID(userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	// 退会済みユーザーはリフレッシュ不可 (#613)
	if user == nil || user.IsWithdrawn() {
		return nil, refreshtoken.ErrInvalidRefreshToken
	}

	resp := &AuthResponse{
		UserID:       user.ID,
		Email:        user.Email,
		Name:         user.Name,
		IsGuest:      user.IsGuest,
		IsAdmin:      user.IsAdmin,
		RefreshToken: newRefreshToken,
	}
	s.attachAuthTokens(resp, user, false)
	return resp, nil
}

// LogoutSession はリフレッシュトークンを失効させる (#616)
func (s *AuthService) LogoutSession(refreshToken string) error {
	if s.refreshTokens == nil || refreshToken == "" {
		return nil
	}
	return s.refreshTokens.Revoke(refreshToken)
}

// lastConfirmedAt は、本人と最後に確かめた時刻を返す。最終ログインと、メールの確認（再確認を含む）のうち新しいほう。
// 再確認を済ませても最終ログイン時刻は書かないので、メールの確認の時刻も見ないと、次のログインでまた再確認を
// 求めてしまう（SOCAIAGENT-1046）。まだ一度もログインしていない（最終ログインが無い）なら nil を返し、
// 今までどおり再確認を求めない。
func lastConfirmedAt(user *models.User) *time.Time {
	if user.LastLoginAt == nil {
		return nil
	}
	if user.EmailVerifiedAt != nil && user.EmailVerifiedAt.After(*user.LastLoginAt) {
		return user.EmailVerifiedAt
	}
	return user.LastLoginAt
}
