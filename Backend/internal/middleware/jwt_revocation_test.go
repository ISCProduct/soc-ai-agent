package middleware_test

import (
	"testing"
	"time"

	"Backend/internal/middleware"
	"Backend/internal/models"
)

func TestUserJWTNotBeforeOK(t *testing.T) {
	issued := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	revoke := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	user := &models.User{UserTokenNotBefore: &revoke}

	if !middleware.UserJWTNotBeforeOK(issued, nil) {
		t.Fatal("失効境界なしは許可される")
	}
	if middleware.UserJWTNotBeforeOK(issued, user) {
		t.Fatal("失効境界より前の JWT は拒否される")
	}
	if !middleware.UserJWTNotBeforeOK(revoke, user) {
		t.Fatal("境界と同時刻の JWT は許可される")
	}
}
