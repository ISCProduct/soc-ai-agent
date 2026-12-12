package github

import (
	"Backend/internal/config"
	"Backend/internal/crypto"
	"Backend/internal/models"
	"errors"
	"fmt"
	"log"
)

// errTokenEncryptionKeyRequired は本番で GitHub トークンを暗号化せずに保存しないための拒否理由。
var errTokenEncryptionKeyRequired = errors.New("本番環境では TOKEN_ENCRYPTION_KEY の設定が必須です")

// CheckTokenStorage は GitHub トークンを保存できる設定かを確かめる。ユーザーを作る前に失敗させるために使う（SOCAIAGENT-903）。
func CheckTokenStorage() error {
	if config.TokenEncryptionKey() == "" && config.IsProduction() {
		return errTokenEncryptionKeyRequired
	}
	return nil
}

// StoreAccessToken GitHubアクセストークンを AES-GCM で暗号化してDBに保存する（#326）
func (s *GitHubService) StoreAccessToken(userID uint, login, accessToken string) error {
	encryptionKey := config.TokenEncryptionKey()
	storedToken := accessToken
	if encryptionKey != "" {
		encrypted, err := crypto.EncryptToken(accessToken, encryptionKey)
		if err != nil {
			log.Printf("[GitHubService] failed to encrypt access token for user %d: %v", userID, err)
			return fmt.Errorf("failed to encrypt access token: %w", err)
		}
		storedToken = encrypted
	} else if config.IsProduction() {
		return errTokenEncryptionKeyRequired
	} else {
		log.Printf("[GitHubService] WARNING: TOKEN_ENCRYPTION_KEY not set, storing access token in plaintext for user %d", userID)
	}
	profile := &models.GitHubProfile{
		UserID:      userID,
		GitHubLogin: login,
		AccessToken: storedToken,
	}
	return s.githubRepo.UpsertProfile(profile)
}

// loadAccessToken StoreAccessToken と対になる復号。鍵未設定時は平文保存として扱う（#326）
func loadAccessToken(userID uint, stored string) (string, error) {
	encryptionKey := config.TokenEncryptionKey()
	if encryptionKey == "" {
		return stored, nil
	}
	decrypted, err := crypto.DecryptToken(stored, encryptionKey)
	if err != nil {
		log.Printf("[GitHubService] failed to decrypt access token for user %d: %v", userID, err)
		return "", &GitHubReauthRequiredError{Reason: "GitHubアクセストークンの復号に失敗しました。GitHubアカウントを再連携してください。"}
	}
	return decrypted, nil
}
