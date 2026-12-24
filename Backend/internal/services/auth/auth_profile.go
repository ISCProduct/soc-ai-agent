package auth

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ErrUserNotFound は対象のユーザーが存在しないことを表す。controller で 404 にする。
var ErrUserNotFound = errors.New("user not found")

// GetUser ユーザー情報取得
func (s *AuthService) GetUser(userID uint) (*AuthResponse, error) {
	user, err := s.userRepo.GetUserByID(userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	if user == nil {
		return nil, ErrUserNotFound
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
		OAuthProvider:            user.OAuthProvider,
	}
	s.attachAuthTokens(resp, user, false)
	return resp, nil
}

// UpdateProfile ユーザープロフィール更新
func (s *AuthService) UpdateProfile(req UpdateProfileRequest) (*AuthResponse, error) {
	if req.UserID == 0 {
		return nil, errors.New("user_id is required")
	}
	if req.TargetLevel != "" && req.TargetLevel != "新卒" && req.TargetLevel != "中途" {
		return nil, errors.New("target_level must be '新卒' or '中途'")
	}

	user, err := s.userRepo.GetUserByID(req.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	if user == nil {
		return nil, ErrUserNotFound
	}

	// 書くのは、このリクエストで決まった項目だけ（SOCAIAGENT-968）。空の名前・志望区分は「変えない」なので書かない。
	// 読んだ時点の値で書き戻すと、その間に管理画面で直した名前などを消してしまう。
	changes := repository.ProfileChanges{
		SchoolName:               &req.SchoolName, // 空文字でも、送られた学校名をそのまま保存する
		CertificationsAcquired:   &req.CertificationsAcquired,
		CertificationsInProgress: &req.CertificationsInProgress,
	}
	if req.Name != "" {
		changes.Name = &req.Name
	}
	if req.TargetLevel != "" {
		changes.TargetLevel = &req.TargetLevel
	}
	// 一時的な DB エラーで在学生の school_id を消さない。消すと担当校の教員の一覧から
	// 黙って外れる。解決を試みられたときだけ反映する（ゲスト昇格と同じ方針 / #1675）。
	// 学校名が変わっていないときは触らない。ドメインで決まった所属（SOCAIAGENT-989）を、
	// 名前の再解決（一致しなければ nil）で消さないため。
	nameUnchanged := user.SchoolID != nil && req.SchoolName == user.SchoolName
	if schoolID, err := s.resolveSchoolID(req.SchoolName, user.OrganizationID); err == nil && !nameUnchanged && !s.domainManagedSchool(req.SchoolName, user) {
		if schoolID == nil {
			log.Printf("[Auth] school_id unresolved on profile update: user=%d organization=%d name=%q",
				user.ID, user.OrganizationID, req.SchoolName)
		}
		changes.SetSchoolID, changes.SchoolID = true, schoolID
	}

	saved, err := s.userRepo.UpdateProfile(context.Background(), user.ID, changes)
	if err != nil {
		return nil, fmt.Errorf("failed to update user: %w", err)
	}
	if !saved {
		return nil, ErrUserNotFound
	}
	// 応答は、書いた内容と同じ changes から作る（書いた値と応答の食い違いを作らない）
	changes.ApplyTo(user)

	// 資格情報はスカウト検索のベクトル化対象に含まれるため、
	// 希望条件の保存だけでなくプロフィール更新でもインデックスを同期する (#1094)
	if s.scoutIndexSyncer != nil {
		s.scoutIndexSyncer.Sync(context.Background(), user.ID)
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
	s.attachAuthTokens(resp, user, false)
	return resp, nil
}

// RequestPasswordReset パスワードリセットメールを送信
func (s *AuthService) RequestPasswordReset(email string) error {
	user, err := s.userRepo.GetUserByEmail(email)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}
	// ユーザーが存在しない・OAuthユーザー・ゲストの場合でも成功を返す（情報漏洩防止）
	if user == nil || user.OAuthProvider != "" || user.IsGuest {
		return nil
	}

	// 32バイトのランダムトークンを生成
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("failed to generate token: %w", err)
	}
	token := base64.URLEncoding.EncodeToString(b)

	expiresAt := time.Now().Add(config.PasswordResetTokenTTL)
	// DB には平文を置かない。メールには平文を送り、照合はハッシュで行う（SOCAIAGENT-693）。
	tokenHash := hashPasswordResetToken(token)
	user.PasswordResetTokenHash = &tokenHash
	user.PasswordResetExpiresAt = &expiresAt

	saved, err := s.userRepo.SetPasswordResetToken(context.Background(), user.ID, tokenHash, expiresAt)
	if err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}
	if !saved {
		// 読んだ後に退会した。存在しないときと同じく成功を返し、メールは送らない
		return nil
	}

	appURL := config.AppURL()
	if s.jobs != nil {
		if err := s.jobs.EnqueueEmailPasswordReset(user.ID, token); err != nil {
			log.Printf("[AuthService] enqueue password reset email failed, fallback sync: %v", err)
			return s.emailService.SendPasswordResetEmail(user.Email, token, appURL)
		}
		return nil
	}
	return s.emailService.SendPasswordResetEmail(user.Email, token, appURL)
}

// ErrPasswordResetTokenInvalid は再設定トークンが空・不明・期限切れであることを表す。
// どれに当たるかは区別しない（トークンの存在を推測させない）(SOCAIAGENT-693)。
var ErrPasswordResetTokenInvalid = errors.New("invalid or expired token")

// ResetPassword トークンを検証して新パスワードをセット
func (s *AuthService) ResetPassword(token, newPassword string) error {
	if token == "" {
		return ErrPasswordResetTokenInvalid
	}
	// 登録と同じ検証。72バイト超を bcrypt に渡して内部のエラー文を返さない（SOCAIAGENT-693）。
	if err := shared.ValidatePassword(newPassword); err != nil {
		return err
	}

	user, err := s.userRepo.GetUserByPasswordResetTokenHash(context.Background(), hashPasswordResetToken(token))
	if err != nil {
		return fmt.Errorf("failed to find user: %w", err)
	}
	if user == nil {
		return ErrPasswordResetTokenInvalid
	}
	if user.PasswordResetExpiresAt == nil || time.Now().After(*user.PasswordResetExpiresAt) {
		return ErrPasswordResetTokenInvalid
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcryptCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// 管理者トークンも失効させる(#1155)。リフレッシュトークンだけ失効させても、
	// 管理者トークンは TTL 切れまで使えてしまい「漏洩に気づいてパスワードを変えた」が効かない。
	// Go から書き、Go から読む（loc=Local と MySQL の session TZ の差に依存しない）
	// トークンが一致し期限内の行に限って書く。読んだ後に使われた・替わったトークンでは確定しない（SOCAIAGENT-968）
	now := time.Now()
	completed, err := s.userRepo.CompletePasswordReset(context.Background(), user.ID,
		hashPasswordResetToken(token), string(hashedPassword), now)
	if err != nil {
		return err
	}
	if !completed {
		return ErrPasswordResetTokenInvalid
	}

	// パスワード変更時は全端末のリフレッシュトークンを失効させる (#616)
	if s.refreshTokens != nil {
		if err := s.refreshTokens.RevokeAllForUser(user.ID); err != nil {
			log.Printf("refresh token revoke all failed user_id=%d error=%v", user.ID, err)
		}
	}
	return nil
}

// hashPasswordResetToken は再設定トークン平文の SHA-256 hex を返す。トークンは高エントロピーの乱数なので bcrypt は不要。
func hashPasswordResetToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// domainManagedSchool は、申告された学校名が、メールのドメインで所属を決める学校か。
// 自己申告で別の学校の契約プランへ切り替えられるのを防ぐ（SOCAIAGENT-989）。いま入っている学校は除く。
func (s *AuthService) domainManagedSchool(name string, user *models.User) bool {
	if s.schoolRepo == nil || name == "" {
		return false
	}
	school, err := s.schoolRepo.FindByName(name, user.OrganizationID)
	if err != nil || school == nil || len(school.EmailDomainList()) == 0 {
		return false
	}
	return user.SchoolID == nil || *user.SchoolID != school.ID
}
