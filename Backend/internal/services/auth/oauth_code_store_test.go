package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func bindHashOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// メモリ版と Redis 版で同じ決まりを守ることを確かめる。
func codeStores(t *testing.T) map[string]*OAuthCodeStore {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return map[string]*OAuthCodeStore{
		"memory": NewOAuthCodeStore(nil),
		"redis":  NewOAuthCodeStore(rdb),
	}
}

func TestOAuthCodeStore_Redeem(t *testing.T) {
	const verifier = "verifier-of-this-browser"
	cases := []struct {
		name     string
		bindHash string
		redeemAs []string
		wantErr  error
	}{
		{"照合値が合えば中身を返す", bindHashOf(verifier), []string{verifier}, nil},
		{"照合値が違えば拒否する", bindHashOf(verifier), []string{"another-browser"}, ErrOAuthBindMismatch},
		{"照合値なしで発行されたコードは拒否する", "", []string{verifier}, ErrOAuthBindMismatch},
		// 受け渡し（SOCAIAGENT-988）: このホストの古い照合値と受け渡しの写しの両方を送る
		{"候補のどれかが合えば中身を返す", bindHashOf(verifier), []string{"stale-host-verifier", verifier}, nil},
		{"空の候補は合わない", bindHashOf(""), []string{"", "x"}, ErrOAuthBindMismatch},
		{"候補が全部違えば拒否する", bindHashOf(verifier), []string{"a", "b"}, ErrOAuthBindMismatch},
		{"候補なしは拒否する", bindHashOf(verifier), nil, ErrOAuthBindMismatch},
	}
	for storeName, store := range codeStores(t) {
		for _, tt := range cases {
			t.Run(storeName+"/"+tt.name, func(t *testing.T) {
				ctx := context.Background()
				code, err := store.Issue(ctx, []byte(`{"user_token":"jwt"}`), tt.bindHash)
				if err != nil {
					t.Fatalf("Issue: %v", err)
				}
				payload, err := store.Redeem(ctx, code, tt.redeemAs...)
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if tt.wantErr == nil && string(payload) != `{"user_token":"jwt"}` {
					t.Fatalf("payload = %q", payload)
				}
			})
		}
	}
}

func TestOAuthCodeStore_SingleUse(t *testing.T) {
	const verifier = "v"
	for storeName, store := range codeStores(t) {
		t.Run(storeName+"/使ったコードは二度と使えない", func(t *testing.T) {
			ctx := context.Background()
			code, _ := store.Issue(ctx, []byte("p"), bindHashOf(verifier))
			if _, err := store.Redeem(ctx, code, verifier); err != nil {
				t.Fatalf("1回目: %v", err)
			}
			if _, err := store.Redeem(ctx, code, verifier); !errors.Is(err, ErrOAuthCodeInvalid) {
				t.Fatalf("2回目 err = %v, want ErrOAuthCodeInvalid", err)
			}
		})
		t.Run(storeName+"/照合値を間違えたコードも消える", func(t *testing.T) {
			ctx := context.Background()
			code, _ := store.Issue(ctx, []byte("p"), bindHashOf(verifier))
			_, _ = store.Redeem(ctx, code, "wrong")
			if _, err := store.Redeem(ctx, code, verifier); !errors.Is(err, ErrOAuthCodeInvalid) {
				t.Fatalf("err = %v, want ErrOAuthCodeInvalid", err)
			}
		})
		t.Run(storeName+"/存在しないコードは拒否する", func(t *testing.T) {
			if _, err := store.Redeem(context.Background(), "no-such-code", verifier); !errors.Is(err, ErrOAuthCodeInvalid) {
				t.Fatalf("err = %v, want ErrOAuthCodeInvalid", err)
			}
		})
	}
}

func TestOAuthCodeStore_Expiry(t *testing.T) {
	const verifier = "v"
	t.Run("memory/期限切れは拒否する", func(t *testing.T) {
		store := NewOAuthCodeStore(nil)
		now := time.Now()
		store.now = func() time.Time { return now }
		code, _ := store.Issue(context.Background(), []byte("p"), bindHashOf(verifier))
		now = now.Add(OAuthCodeTTL + time.Second)
		if _, err := store.Redeem(context.Background(), code, verifier); !errors.Is(err, ErrOAuthCodeInvalid) {
			t.Fatalf("err = %v, want ErrOAuthCodeInvalid", err)
		}
	})
	t.Run("redis/期限切れは拒否する", func(t *testing.T) {
		mr := miniredis.RunT(t)
		rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		defer rdb.Close()
		store := NewOAuthCodeStore(rdb)
		code, _ := store.Issue(context.Background(), []byte("p"), bindHashOf(verifier))
		mr.FastForward(OAuthCodeTTL + time.Second)
		if _, err := store.Redeem(context.Background(), code, verifier); !errors.Is(err, ErrOAuthCodeInvalid) {
			t.Fatalf("err = %v, want ErrOAuthCodeInvalid", err)
		}
	})
}

func TestOAuthCodeStore_CodesAreUnique(t *testing.T) {
	store := NewOAuthCodeStore(nil)
	seen := map[string]bool{}
	for range 100 {
		code, err := store.Issue(context.Background(), []byte("p"), "h")
		if err != nil {
			t.Fatal(err)
		}
		if len(code) < 43 || seen[code] {
			t.Fatalf("推測しにくい一意なコードではない: %q", code)
		}
		seen[code] = true
	}
}

// Redis が不通（起動時から落ちている）でもログインが止まらず、メモリに置いて引き換えられる。
// 復旧後は新しいコードが Redis に入る。
func TestOAuthCodeStore_RedisDown_FallsBackToMemoryThenRecovers(t *testing.T) {
	mr := miniredis.NewMiniRedis()
	if err := mr.StartAddr("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	addr := mr.Addr()
	mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: addr, DialerRetries: 1, MaxRetries: 1})
	t.Cleanup(func() { _ = rdb.Close() })
	s := NewOAuthCodeStore(rdb)
	ctx := context.Background()

	code, err := s.Issue(ctx, []byte("p1"), bindHashOf("v"))
	if err != nil {
		t.Fatalf("Redis 不通でも Issue は成功するべき: %v", err)
	}
	// 復旧する前に引き換えられる（メモリ）
	if got, err := s.Redeem(ctx, code, "v"); err != nil || string(got) != "p1" {
		t.Fatalf("不通中の引き換え: %q %v", got, err)
	}

	// 不通中に発行し、復旧後に引き換えてもよい
	code2, err := s.Issue(ctx, []byte("p2"), bindHashOf("v"))
	if err != nil {
		t.Fatal(err)
	}
	mr2 := miniredis.NewMiniRedis()
	if err := mr2.StartAddr(addr); err != nil {
		t.Skipf("同じポートを再取得できない: %v", err)
	}
	t.Cleanup(mr2.Close)
	if got, err := s.Redeem(ctx, code2, "v"); err != nil || string(got) != "p2" {
		t.Fatalf("復旧後の引き換え（メモリで発行したコード）: %q %v", got, err)
	}

	// 復旧後に発行したコードは Redis に入る
	code3, err := s.Issue(ctx, []byte("p3"), bindHashOf("v"))
	if err != nil {
		t.Fatal(err)
	}
	if len(mr2.Keys()) != 1 {
		t.Fatalf("復旧後のコードが Redis に入っていない: %v", mr2.Keys())
	}
	if _, err := s.Redeem(ctx, code3, "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem(ctx, code3, "v"); !errors.Is(err, ErrOAuthCodeInvalid) {
		t.Fatalf("再引き換えは無効のはず: %v", err)
	}
}
