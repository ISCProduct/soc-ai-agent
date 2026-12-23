package auth

import (
	"context"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// raceRehashRepo は、再ハッシュの保存の直前に、別の処理が DB のハッシュを dbHashAfter に替えた状態を真似る
// （UpdatePasswordHash は読んだときのハッシュに一致しないので false になる）。
type raceRehashRepo struct {
	*userRepoAuthStub
	dbHashAfter string
}

func (r *raceRehashRepo) UpdatePasswordHash(_ context.Context, _ uint, _, _ string) (bool, error) {
	r.user.Password = r.dbHashAfter
	return false, nil
}

// SOCAIAGENT-968 のレビュー: 同じ利用者の同時のログインで、先のログインが再ハッシュを保存していても、
// 後のログインは今のハッシュで確かめ直して成功する（正しいパスワードを 401 にしない）。
func TestLogin_ConcurrentRehashStillLogsIn(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	user := loginTestUser(t, bcrypt.MinCost, nil)
	other, err := bcrypt.GenerateFromPassword([]byte("password123"), bcryptCost) // 先のログインが保存した再ハッシュ
	if err != nil {
		t.Fatal(err)
	}
	repo := &raceRehashRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, dbHashAfter: string(other)}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(LoginRequest{Email: "user@example.com", Password: "password123"}, 0)
	if err != nil || resp == nil {
		t.Fatalf("同時のログインが失敗した: resp=%+v err=%v", resp, err)
	}
	if user.Password != string(other) || user.LastLoginAt == nil {
		t.Errorf("先のログインのハッシュのまま最終ログインを確定していない: password_kept=%v last_login=%v", user.Password == string(other), user.LastLoginAt)
	}
}

// 読んだ後にパスワードが替わっていたら（再設定の確定）、古いパスワードで確かめたログインは拒否する。
func TestLogin_PasswordChangedDuringLoginIsRejected(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	user := loginTestUser(t, bcrypt.MinCost, nil)
	changed, err := bcrypt.GenerateFromPassword([]byte("new-password-456"), bcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	repo := &raceRehashRepo{userRepoAuthStub: &userRepoAuthStub{user: user}, dbHashAfter: string(changed)}
	resp, err := NewAuthService(repo, &pendingRepoAuthStub{}, nil).Login(LoginRequest{Email: "user@example.com", Password: "password123"}, 0)
	if err == nil || resp != nil || err.Error() != "invalid email or password" {
		t.Fatalf("パスワードが替わったのにログインできた: resp=%+v err=%v", resp, err)
	}
	if user.LastLoginAt != nil {
		t.Errorf("拒否したのに最終ログインを書いた")
	}
}
