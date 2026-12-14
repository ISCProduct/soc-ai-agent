package middleware

import (
	"errors"
	"fmt"
	"time"

	"Backend/internal/models"

	"github.com/golang-jwt/jwt/v5"
)

// jwtTTL はアクセストークンの有効期間。
// 短TTL化しリフレッシュトークン（#616）で更新する。失効はリフレッシュトークン側で管理。
const jwtTTL = 1 * time.Hour

type userClaims struct {
	Email string `json:"email"`
	jwt.RegisteredClaims
}

// GenerateJWT はユーザーID・メールアドレス・シークレットからJWTを生成する
func GenerateJWT(userID uint, email, secret string) (string, error) {
	claims := userClaims{
		Email: email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   fmt.Sprintf("%d", userID),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(jwtTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// ParseJWT はJWTを検証してユーザーIDとメールアドレスを返す
func ParseJWT(tokenStr, secret string) (userID uint, email string, err error) {
	userID, email, _, err = ParseJWTWithIssuedAt(tokenStr, secret)
	return userID, email, err
}

// ParseJWTWithIssuedAt は JWT を検証し、ユーザーID・メール・発行時刻を返す。
func ParseJWTWithIssuedAt(tokenStr, secret string) (userID uint, email string, issuedAt time.Time, err error) {
	token, err := jwt.ParseWithClaims(tokenStr, &userClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		return 0, "", time.Time{}, err
	}

	claims, ok := token.Claims.(*userClaims)
	if !ok || !token.Valid {
		return 0, "", time.Time{}, errors.New("invalid token claims")
	}

	sub, err := claims.GetSubject()
	if err != nil || sub == "" {
		return 0, "", time.Time{}, errors.New("missing subject in token")
	}

	var id uint64
	if _, err := fmt.Sscanf(sub, "%d", &id); err != nil {
		return 0, "", time.Time{}, errors.New("invalid subject in token")
	}
	if claims.IssuedAt == nil {
		return 0, "", time.Time{}, errors.New("missing issued at in token")
	}
	return uint(id), claims.Email, claims.IssuedAt.Time, nil
}

// UserJWTNotBeforeOK は、発行時刻がユーザー個別の失効境界より後かを返す。
func UserJWTNotBeforeOK(issuedAt time.Time, user *models.User) bool {
	if user == nil || user.UserTokenNotBefore == nil {
		return true
	}
	return !issuedAt.Before(*user.UserTokenNotBefore)
}
