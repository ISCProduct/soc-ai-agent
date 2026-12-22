package queue

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"

	"Backend/internal/config"
)

// メールのジョブ（企業向けは SOCAIAGENT-953、学生向けは SOCAIAGENT-969）の秘密部分（トークン・本文）を暗号化する。

// sealKeyInfo は鍵の用途。TOKEN_ENCRYPTION_KEY をそのまま使わず、HKDF で用途専用の鍵を導出する。
const sealKeyInfo = "soc-queue-email-v1"

// errNoSealKey は暗号鍵が無いこと。鍵無しの暗号化は誰でも復号できるので投入しない（呼び出し側が直接送る）。
var errNoSealKey = errors.New("queue: TOKEN_ENCRYPTION_KEY is not set")

func sealAEAD() (cipher.AEAD, error) {
	secret := config.TokenEncryptionKey()
	if secret == "" {
		return nil, errNoSealKey
	}
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, sealKeyInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// companyEmailAAD・scoutOfferAAD は暗号文をジョブの種別と ID に結びつける（AES-GCM の追加認証データ）。
// 別の ID・種別のペイロードへ sealed を付け替えると復号に失敗する。
func companyEmailAAD(taskType string, companyUserID uint) []byte {
	return fmt.Appendf(nil, "%s|%d", taskType, companyUserID)
}

// userEmailAAD は学生向けメール（認証・再認証・パスワード再設定）の暗号文を、種別とユーザー ID に結びつける。
func userEmailAAD(taskType string, userID uint) []byte {
	return fmt.Appendf(nil, "%s|%d", taskType, userID)
}

// registrationEmailAAD は仮登録メールの暗号文を種別に結びつける（仮登録には ID が無い）。
func registrationEmailAAD() []byte {
	return []byte(TaskEmailRegistration)
}

func scoutOfferAAD(scoutID, userID uint) []byte {
	return fmt.Appendf(nil, "%s|%d|%d", TaskEmailScoutOffer, scoutID, userID)
}

func seal(plain string, aad []byte) (string, error) {
	aead, err := sealAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plain), aad)), nil
}

func unseal(sealed string, aad []byte) (string, error) {
	aead, err := sealAEAD()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", fmt.Errorf("queue: decode sealed: %w", err)
	}
	if len(raw) < aead.NonceSize() {
		return "", errors.New("queue: sealed too short")
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], aad)
	if err != nil {
		return "", errors.New("queue: sealed does not match this job")
	}
	return string(plain), nil
}
