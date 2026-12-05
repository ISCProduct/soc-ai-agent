package auth

import (
	"Backend/internal/models"
	"context"
	"errors"
	"testing"
	"time"
)

// SOCAIAGENT-721: 日次掃除が先に退会させた行は昇格できない。
func TestRegister_掃除で退会済みのゲストは昇格できない(t *testing.T) {
	now := time.Now()
	guest := &models.User{
		ID:          42,
		IsGuest:     true,
		Email:       "guest-42@example.com",
		WithdrawnAt: &now,
	}
	repo := &userRepoAuthStub{user: guest}
	service := NewAuthService(repo, &pendingRepoAuthStub{}, nil)

	_, err := service.Register(RegisterRequest{
		Email:    "student@example.com",
		Password: "password123",
		Name:     "山田太郎",
	}, 0, guest.ID)
	if !errors.Is(err, ErrGuestNotPromotable) {
		t.Fatalf("err = %v, want ErrGuestNotPromotable", err)
	}
}

// PromoteGuestUser が false を返したら（判定後に掃除が勝った）昇格失敗にする。
func TestRegister_PromoteGuestUserが0件なら昇格失敗(t *testing.T) {
	guest := &models.User{ID: 42, IsGuest: true, Email: "guest-42@example.com"}
	repo := &blockPromoteRepo{userRepoAuthStub: userRepoAuthStub{user: guest}}
	service := NewAuthService(repo, &pendingRepoAuthStub{}, nil)

	_, err := service.Register(RegisterRequest{
		Email:    "student@example.com",
		Password: "password123",
		Name:     "山田太郎",
	}, 0, guest.ID)
	if !errors.Is(err, ErrGuestNotPromotable) {
		t.Fatalf("err = %v, want ErrGuestNotPromotable", err)
	}
	if !guest.IsGuest {
		t.Fatal("スタブ上のゲスト行まで本登録扱いになっている")
	}
}

type blockPromoteRepo struct {
	userRepoAuthStub
}

func (r *blockPromoteRepo) PromoteGuestUser(context.Context, *models.User) (bool, error) {
	return false, nil
}
