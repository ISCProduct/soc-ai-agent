package auth

import (
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/safego"
	"Backend/internal/services/shared"
	"Backend/internal/services/tenantbinding"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ErrEmailAlreadyExists は登録しようとしたメールアドレスが登録済みであることを表す。controller で 409 にする。
var ErrEmailAlreadyExists = errors.New("email already exists")

func (s *AuthService) RequestRegistration(email string) error {
	if email == "" {
		return errors.New("email is required")
	}

	// 既存ユーザーチェック
	existing, err := s.userRepo.GetUserByEmail(email)
	if err != nil {
		return fmt.Errorf("failed to check existing user: %w", err)
	}
	if existing != nil {
		return ErrEmailAlreadyExists
	}

	// 以前の仮登録を削除
	if err := s.pendingRepo.DeleteByEmail(email); err != nil {
		log.Printf("[AuthService] failed to delete previous pending registration for %s: %v", maskEmail(email), err)
	}

	// トークン生成
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("failed to generate token: %w", err)
	}
	token := base64.URLEncoding.EncodeToString(b)

	pending := &models.PendingRegistration{
		Token:     token,
		Email:     email,
		ExpiresAt: time.Now().Add(config.PendingRegistrationTokenTTL),
	}
	if err := s.pendingRepo.Create(pending); err != nil {
		return fmt.Errorf("failed to save pending registration: %w", err)
	}

	if s.jobs != nil {
		if err := s.jobs.EnqueueEmailRegistration(token); err != nil {
			log.Printf("[AuthService] enqueue registration email failed, fallback sync: %v", err)
			return s.emailService.SendRegistrationEmail(email, token)
		}
		return nil
	}
	return s.emailService.SendRegistrationEmail(email, token)
}

// ValidateRegistrationToken 仮登録トークンを検証してメールアドレスを返す
func (s *AuthService) ValidateRegistrationToken(token string) (string, error) {
	pending, err := s.pendingRepo.FindByToken(token)
	if err != nil {
		return "", fmt.Errorf("failed to find token: %w", err)
	}
	if pending == nil {
		return "", errors.New("invalid or expired token")
	}
	return pending.Email, nil
}

// Register 新規ユーザー登録
// tenantOrgID はHostサブドメインから解決された組織ID（0の場合はデフォルト組織へ所属）。
// Register は本登録を行う。
//
// promoteGuestUserID が 0 でなければ、そのゲスト行を昇格させる（新規作成しない）。
// ゲストのまま診断まで進める仕様のため、作り直すと user_id が変わり、
// 診断結果・マッチ結果・チャット履歴が取り残される（#1374）。
//
// 呼び出し側は promoteGuestUserID を必ず認証済みトークンから渡すこと。
// リクエストボディの値を信用すると、他人のゲストアカウントを奪える。
func (s *AuthService) Register(req RegisterRequest, tenantOrgID uint, promoteGuestUserID uint) (*AuthResponse, error) {
	// バリデーション
	if req.Email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}
	if err := shared.ValidatePassword(req.Password); err != nil {
		return nil, err
	}
	// 学園の判別（SOCAIAGENT-988）。登録の時点ではメールが未確認なので、ここでは結び付けない（メール認証の完了時に移す）。
	// 別の学園のドメイン・ドメインを設定した学園のサブドメインでドメイン外（J6）なら、仮登録のトークンを使う前に拒否する。
	decision, err := s.binder.ForNew(context.Background(), req.Email, false, true, tenantOrgID)
	if err != nil {
		return nil, err
	}
	// 学園のホストでも、未確認のメールでは学園に入れない（既定組織で作り、メール認証の完了時に移す）
	tenantOrgID = decision.OrgID
	// メールのドメインで学校まで決まったときの学校（SOCAIAGENT-989）。決まらなければ従来の学校名で解決する
	domainSchoolID := decision.SchoolID

	// トークン検証
	var claimCompanyID, claimSubmissionID *uint
	if req.RegistrationToken != "" {
		pending, err := s.pendingRepo.FindByToken(req.RegistrationToken)
		if err != nil {
			return nil, fmt.Errorf("failed to validate token: %w", err)
		}
		if pending == nil || pending.Email != req.Email {
			return nil, errors.New("invalid or expired registration token")
		}
		claimCompanyID = pending.CompanyID
		claimSubmissionID = pending.SubmissionID
	}
	if req.TargetLevel == "" {
		req.TargetLevel = "新卒"
	}
	if req.TargetLevel != "新卒" && req.TargetLevel != "中途" {
		return nil, errors.New("target_level must be '新卒' or '中途'")
	}
	// 既定値の補完は新規作成用。昇格では「学校名が送られてこなかった」ことを
	// 保てないと、ゲストが自分で設定した学校名を既定値で潰してしまう。
	// フロントの register() は school_name を送らないので、この上書きは常に起きる。
	requestedSchoolName := strings.TrimSpace(req.SchoolName)
	if requestedSchoolName == "" {
		req.SchoolName = config.SchoolName()
	}

	// 既存ユーザーチェック
	existingUser, err := s.userRepo.GetUserByEmail(req.Email)
	if err != nil {
		return nil, fmt.Errorf("failed to check existing user: %w", err)
	}
	if existingUser != nil {
		return nil, ErrEmailAlreadyExists
	}

	// パスワードハッシュ化
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	// ゲストからの昇格か、新規作成かを決める。
	var user *models.User
	promoting := false
	if promoteGuestUserID != 0 {
		guest, err := s.userRepo.GetUserByID(promoteGuestUserID)
		if err != nil {
			return nil, fmt.Errorf("failed to load guest user: %w", err)
		}
		if err := PromotableGuest(guest); err != nil {
			// 黙って新規作成しない。診断をやり直すことになるのに
			// 画面上は成功に見えるため、呼び出し側に判断させる。
			return nil, err
		}
		// 既定値で補完した名前ではなく、実際に送られてきた名前だけを反映する。
		// 解決できなかった場合（エラー含む）は nil が渡り、applyRegistrationToGuest 側で
		// 既存の school_id を保つ。
		guestSchoolID, _ := s.resolveSchoolID(requestedSchoolName, guest.OrganizationID)
		applyRegistrationToGuest(guest, req, requestedSchoolName, string(hashedPassword), guestSchoolID)
		user = guest
		promoting = true
	} else {
		// 新規作成なので保つべき既存値は無い。解決できなければ nil のままにする。
		newUserSchoolID := domainSchoolID
		if newUserSchoolID == nil {
			newUserSchoolID, _ = s.resolveSchoolID(req.SchoolName, tenantOrgID)
		}
		user = &models.User{
			Email:                    req.Email,
			Password:                 string(hashedPassword),
			Name:                     req.Name,
			IsGuest:                  false,
			TargetLevel:              req.TargetLevel,
			SchoolName:               req.SchoolName,
			SchoolID:                 newUserSchoolID,
			IsAdmin:                  false,
			CertificationsAcquired:   req.CertificationsAcquired,
			CertificationsInProgress: req.CertificationsInProgress,
			OrganizationID:           tenantOrgID,
		}
	}

	// メール認証トークン生成（有効期限 24 時間）（#330）
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("failed to generate verification token: %w", err)
	}
	user.EmailVerificationToken = base64.URLEncoding.EncodeToString(tokenBytes)
	emailVerExpires := time.Now().Add(24 * time.Hour)
	user.EmailVerificationExpires = &emailVerExpires
	user.RegistrationConsent = req.Versions

	if promoting {
		// 無条件 Save だと、日次掃除が先に退会させた行を本登録で上書きしてしまう（SOCAIAGENT-721）。
		ok, err := s.userRepo.PromoteGuestUser(context.Background(), user)
		if err != nil {
			return nil, fmt.Errorf("failed to promote guest user: %w", err)
		}
		if !ok {
			return nil, ErrGuestNotPromotable
		}
		log.Printf("[AuthService] guest promoted to registered account %s", guestPromotionLogLabel(user.ID))
	} else if err := s.userRepo.CreateUser(user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// 同意を含む登録の保存に失敗したときは、同じリンクで再試行できるようにする。
	if req.RegistrationToken != "" {
		if err := s.pendingRepo.DeleteByEmail(req.Email); err != nil {
			log.Printf("[AuthService] failed to delete used registration token for %s: %v", maskEmail(req.Email), err)
		}
	}

	if s.ownershipClaimer != nil {
		s.ownershipClaimer.ClaimOwnershipOnRegister(user.ID, claimCompanyID, claimSubmissionID)
	}

	// 認証メール送信（失敗しても登録は成功扱い）
	s.dispatchVerificationEmail(user)

	return buildRegisterResponse(user)
}

// dispatchVerificationEmail は、user に保存済みの認証トークンでメール認証のメールを送る。
// 送信の失敗は呼び出し側へ返さない(登録・再送のどちらも、メールが出ないだけで処理は成立している)。
func (s *AuthService) dispatchVerificationEmail(user *models.User) {
	appURL := config.AppURL()
	// 未注入で goroutine に入ると nil 参照でプロセスごと落ちる。
	// メールが出ないだけなら登録は成立しているので、ログに残して続ける。
	if s.emailService == nil {
		log.Printf("[AuthService] email service is not configured; skipped verification email for %s", guestPromotionLogLabel(user.ID))
		return
	}
	if s.jobs != nil {
		if err := s.jobs.EnqueueEmailVerification(user.ID, user.EmailVerificationToken); err != nil {
			log.Printf("[AuthService] enqueue verification email failed, fallback goroutine: %v", err)
			safego.Go(func() {
				if err := s.emailService.SendVerificationEmail(user, user.EmailVerificationToken, appURL); err != nil {
					log.Printf("[AuthService] failed to send verification email to %s: %v", guestPromotionLogLabel(user.ID), err)
				}
			})
		}
	} else {
		safego.Go(func() {
			if err := s.emailService.SendVerificationEmail(user, user.EmailVerificationToken, appURL); err != nil {
				log.Printf("[AuthService] failed to send verification email to %s: %v", guestPromotionLogLabel(user.ID), err)
			}
		})
	}
}

// buildRegisterResponse は登録・昇格どちらでも同じ内容を返す。
func buildRegisterResponse(user *models.User) (*AuthResponse, error) {
	return &AuthResponse{
		UserID:                   user.ID,
		Email:                    user.Email,
		Name:                     user.Name,
		IsGuest:                  user.IsGuest,
		TargetLevel:              user.TargetLevel,
		SchoolName:               user.SchoolName,
		IsAdmin:                  user.IsAdmin,
		CertificationsAcquired:   user.CertificationsAcquired,
		CertificationsInProgress: user.CertificationsInProgress,
		EmailVerified:            false,
	}, nil
}

// VerifyEmail トークンを検証してメールを認証済みにする（#330: 有効期限チェック追加）
func (s *AuthService) VerifyEmail(token string) error {
	if token == "" {
		return errors.New("token is required")
	}
	user, err := s.userRepo.GetUserByVerificationToken(token)
	if err != nil {
		return fmt.Errorf("failed to find user: %w", err)
	}
	if user == nil {
		return errors.New("invalid or expired token")
	}
	// 有効期限チェック（ExpiresAt が設定されている場合のみ）
	if user.EmailVerificationExpires != nil && time.Now().After(*user.EmailVerificationExpires) {
		return errors.New("invalid or expired token")
	}
	// 認証済みの印とトークンの列だけを、トークンがまだ同じ行に限って書く（SOCAIAGENT-968）
	now := time.Now()
	verified, err := s.userRepo.MarkEmailVerified(context.Background(), user.ID, token, now)
	if err != nil {
		return err
	}
	if !verified {
		return errors.New("invalid or expired token")
	}
	user.EmailVerifiedAt = &now
	user.EmailVerificationToken = ""
	user.EmailVerificationExpires = nil
	// メールが確認できたので、既定組織にいればドメインの学園へ移す（SOCAIAGENT-988）。
	// 移せなくても認証は済んでいる。次のログインでもう一度判定するので、ログに残して続ける。
	var redirect *tenantbinding.RedirectError
	if err := s.binder.ForExisting(context.Background(), user, true, 0); err != nil && !errors.As(err, &redirect) {
		log.Printf("[AuthService] tenant binding after email verification failed user_id=%d: %v", user.ID, err)
	}
	return nil
}
