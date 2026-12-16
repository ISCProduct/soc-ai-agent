package auth

import (
	"context"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/shared"

	"golang.org/x/crypto/bcrypt"
)

// SOCAIAGENT-968 のレビュー: 用途ごとの更新が 0 件（読んだ後に状態が変わった）だったときの、各サービスの扱い。

// notAppliedRepo は、指定した更新だけ「条件に合う行が無かった」（false）を返す。ほかは userRepoAuthStub と同じ。
type notAppliedRepo struct {
	*userRepoAuthStub
	touch, rehash, reVerify, markVerified, resetToken, profile bool
}

// GetUserByVerificationToken は確認トークンで行を引く（DB から読むのと同じくコピーを返す）。
func (r *notAppliedRepo) GetUserByVerificationToken(token string) (*models.User, error) {
	if r.user != nil && token != "" && r.user.EmailVerificationToken == token {
		u := *r.user
		return &u, nil
	}
	return nil, nil
}
func (r *notAppliedRepo) TouchLastLogin(ctx context.Context, id uint, hash string, at time.Time) (bool, error) {
	if r.touch {
		return false, nil
	}
	return r.userRepoAuthStub.TouchLastLogin(ctx, id, hash, at)
}
func (r *notAppliedRepo) UpdatePasswordHash(ctx context.Context, id uint, oldHash, newHash string) (bool, error) {
	if r.rehash {
		return false, nil
	}
	return r.userRepoAuthStub.UpdatePasswordHash(ctx, id, oldHash, newHash)
}
func (r *notAppliedRepo) RequireEmailReVerification(ctx context.Context, id uint, token string, exp time.Time) (bool, error) {
	if r.reVerify {
		return false, nil
	}
	return r.userRepoAuthStub.RequireEmailReVerification(ctx, id, token, exp)
}
func (r *notAppliedRepo) MarkEmailVerified(ctx context.Context, id uint, token string, at time.Time) (bool, error) {
	if r.markVerified {
		return false, nil
	}
	return r.userRepoAuthStub.MarkEmailVerified(ctx, id, token, at)
}
func (r *notAppliedRepo) SetPasswordResetToken(ctx context.Context, id uint, hash string, exp time.Time) (bool, error) {
	if r.resetToken {
		return false, nil
	}
	return r.userRepoAuthStub.SetPasswordResetToken(ctx, id, hash, exp)
}
func (r *notAppliedRepo) UpdateProfile(ctx context.Context, id uint, ch repository.ProfileChanges) (bool, error) {
	if r.profile {
		return false, nil
	}
	return r.userRepoAuthStub.UpdateProfile(ctx, id, ch)
}

// mailJobsSpy は、メールのジョブ投入を数える。
type mailJobsSpy struct {
	shared.JobEnqueuer
	passwordResets, reVerifications int
}

func (s *mailJobsSpy) EnqueueEmailPasswordReset(string, string, string) error {
	s.passwordResets++
	return nil
}
func (s *mailJobsSpy) EnqueueEmailReVerification(uint, string, string, string, string) error {
	s.reVerifications++
	return nil
}

func TestLogin_NotConfirmedDoesNotIssueTokens(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: loginTestUser(t, bcryptCost, nil)}, touch: true}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(LoginRequest{Email: "user@example.com", Password: "password123"}, 0)
	if err == nil || resp != nil {
		t.Fatalf("ログインを確定できなかったのにトークンを出した: resp=%+v err=%v", resp, err)
	}
}

// 再ハッシュを書けなかった（読んだ後にパスワードが替わっていない＝別の理由）ときは、元のハッシュで確定する。
func TestLogin_RehashNotAppliedConfirmsWithPreviousHash(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	user := loginTestUser(t, bcrypt.MinCost, nil)
	previous := user.Password
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, rehash: true}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(LoginRequest{Email: "user@example.com", Password: "password123"}, 0)
	if err != nil || resp == nil {
		t.Fatalf("login: resp=%+v err=%v", resp, err)
	}
	if user.Password != previous || user.LastLoginAt == nil {
		t.Errorf("元のハッシュのまま確定していない: password_changed=%v last_login=%v", user.Password != previous, user.LastLoginAt)
	}
}

func TestLogin_ReVerificationNotAppliedSendsNoEmail(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	old := time.Now().Add(-config.ReVerificationInactiveDuration - time.Hour)
	user := loginTestUser(t, bcryptCost, &old) // 最終ログインが古いので、メールの確認をやり直させる
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, reVerify: true}
	jobs := &mailJobsSpy{}
	svc := NewAuthService(repo, &pendingRepoAuthStub{}, nil)
	svc.SetJobEnqueuer(jobs)
	resp, err := svc.Login(LoginRequest{Email: "user@example.com", Password: "password123"}, 0)
	if err == nil || resp != nil || jobs.reVerifications != 0 {
		t.Fatalf("書けなかったのに進めた: resp=%+v err=%v mails=%d", resp, err, jobs.reVerifications)
	}
}

func TestRequestPasswordReset_NotAppliedSendsNoEmail(t *testing.T) {
	user := loginTestUser(t, bcryptCost, nil)
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, resetToken: true}
	jobs := &mailJobsSpy{}
	svc := NewAuthService(repo, &pendingRepoAuthStub{}, nil)
	svc.SetJobEnqueuer(jobs)
	if err := svc.RequestPasswordReset(user.Email); err != nil {
		t.Fatalf("存在しないときと同じく成功を返す: %v", err)
	}
	if jobs.passwordResets != 0 {
		t.Errorf("トークンを書けなかったのにメールを送った: %d", jobs.passwordResets)
	}
}

func TestVerifyEmail_NotAppliedFails(t *testing.T) {
	user := loginTestUser(t, bcryptCost, nil)
	user.EmailVerifiedAt, user.EmailVerificationToken = nil, "tok"
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, markVerified: true}
	if err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).VerifyEmail("tok"); err == nil {
		t.Fatal("認証済みにできなかったのに成功を返した")
	}
	if user.EmailVerifiedAt != nil {
		t.Error("認証済みにした")
	}
}

func TestUpdateProfile_NotAppliedFails(t *testing.T) {
	user := loginTestUser(t, bcryptCost, nil)
	repo := &notAppliedRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, profile: true}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).UpdateProfile(UpdateProfileRequest{UserID: user.ID, Name: "新しい名前"})
	if err == nil || resp != nil {
		t.Fatalf("書けなかったのに成功を返した: resp=%+v err=%v", resp, err)
	}
	if err.Error() != "user not found" {
		t.Errorf("err = %v, want user not found", err)
	}
}
