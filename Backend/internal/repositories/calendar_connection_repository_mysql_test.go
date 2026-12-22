package repositories

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
)

// 実 MySQL で、企業のカレンダー連携の state の使い捨てと、連携の保存・解除・再連携を確かめる（SOCAIAGENT-923）。
func newCalendarConnectionMySQLRepo(t *testing.T) *CalendarConnectionRepository {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "calendar_conn")
	// 外部キーの参照先だけ用意する。
	if err := db.Exec("CREATE TABLE company_users (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO company_users (id) VALUES (7), (8)").Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"create_calendar_connections", "create_calendar_oauth_states"} {
		files, err := filepath.Glob("../../migrations/*_" + name + ".up.sql")
		if err != nil || len(files) != 1 {
			t.Fatalf("マイグレーションが見つからない: %v %v", files, err)
		}
		ddl, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(ddl)).Error; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return NewCalendarConnectionRepository(db)
}

func TestCalendarConnectionMySQL_stateは1回だけ取り出せる(t *testing.T) {
	repo := newCalendarConnectionMySQLRepo(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	for _, st := range []*models.CalendarOAuthState{
		{StateHash: strings.Repeat("a", 64), CompanyUserID: 7, Provider: "google", EncryptedCodeVerifier: "v", ExpiresAt: now.Add(10 * time.Minute), CreatedAt: now},
		{StateHash: strings.Repeat("b", 64), CompanyUserID: 7, Provider: "google", EncryptedCodeVerifier: "v", ExpiresAt: now.Add(-time.Second), CreatedAt: now},
	} {
		if err := repo.CreateOAuthState(ctx, st); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	got := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, completion := "enc-code", strings.Repeat("d", 64)
			st, err := repo.ConsumeOAuthState(ctx, strings.Repeat("a", 64), &code, &completion, now)
			if err != nil {
				t.Error(err)
				return
			}
			if st != nil {
				mu.Lock()
				got++
				mu.Unlock()
				if st.CompanyUserID != 7 || st.ConsumedAt == nil {
					t.Errorf("取り出した行が違う: %+v", st)
				}
			}
		}()
	}
	wg.Wait()
	if got != 1 {
		t.Fatalf("同時に取り出して成功したのは %d 回（1回のはず）", got)
	}
	if st, err := repo.ConsumeOAuthState(ctx, strings.Repeat("b", 64), nil, nil, now); err != nil || st != nil {
		t.Fatalf("期限切れは取り出せない: %+v %v", st, err)
	}
	if st, err := repo.ConsumeOAuthState(ctx, strings.Repeat("c", 64), nil, nil, now); err != nil || st != nil {
		t.Fatalf("無い state: %+v %v", st, err)
	}

	// 完了コードも1回だけ取り出せる
	got = 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := repo.TakeCompletion(ctx, strings.Repeat("d", 64), now)
			if err != nil {
				t.Error(err)
				return
			}
			if st != nil {
				mu.Lock()
				got++
				mu.Unlock()
				if st.EncryptedCode == nil || *st.EncryptedCode != "enc-code" || st.CompanyUserID != 7 {
					t.Errorf("取り出した行が違う: %+v", st)
				}
			}
		}()
	}
	wg.Wait()
	if got != 1 {
		t.Fatalf("完了コードを取り出せたのは %d 回（1回のはず）", got)
	}
	if st, err := repo.TakeCompletion(ctx, strings.Repeat("d", 64), now); err != nil || st != nil {
		t.Fatalf("使用済みの完了コード: %+v %v", st, err)
	}
}

func TestCalendarConnectionMySQL_保存と解除と再連携(t *testing.T) {
	repo := newCalendarConnectionMySQLRepo(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	if c, err := repo.FindConnection(ctx, 7, "google"); err != nil || c != nil {
		t.Fatalf("未連携は nil: %+v %v", c, err)
	}
	if err := repo.SaveConnection(ctx, 7, "google", "enc-1", "s1 s2", now); err != nil {
		t.Fatal(err)
	}
	if err := repo.RevokeConnection(ctx, 7, "google", now); err != nil {
		t.Fatal(err)
	}
	c, err := repo.FindConnection(ctx, 7, "google")
	if err != nil || c == nil || c.Active() || c.EncryptedRefreshToken != nil || c.RevokedAt == nil {
		t.Fatalf("解除で token を消して revoked_at を入れる: %+v %v", c, err)
	}
	if err := repo.SaveConnection(ctx, 7, "google", "enc-2", "s1 s2", now.Add(time.Minute)); err != nil {
		t.Fatalf("再連携（同じ行の上書き）: %v", err)
	}
	c, _ = repo.FindConnection(ctx, 7, "google")
	if !c.Active() || *c.EncryptedRefreshToken != "enc-2" || c.RevokedAt != nil {
		t.Fatalf("再連携できていない: %+v", c)
	}
	if other, _ := repo.FindConnection(ctx, 8, "google"); other != nil {
		t.Fatal("他の面接官の連携が見える")
	}
	if err := repo.SaveConnection(ctx, 7, "outlook", "enc", "", now); err == nil {
		t.Fatal("未知のプロバイダは CHECK 制約で弾く")
	}
}
