package repositories

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// 実 MySQL での確認（SOCAIAGENT-694）。TEST_MYSQL_DSN が無ければ Skip（CI は MySQL なし）。
// 使い捨てのデータベースを作って消すので、既存のデータベースには触れない。
//
//	TEST_MYSQL_DSN='root:pass@tcp(127.0.0.1:3306)/?parseTime=true&loc=UTC'
func realMySQLForScout(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "scout_quota_test")
	// 本番スキーマ（000045/000046）の、この処理に関わる列と制約だけ。
	for _, q := range []string{
		"CREATE TABLE companies (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY) ENGINE=InnoDB",
		"CREATE TABLE users (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY) ENGINE=InnoDB",
		"CREATE TABLE scouts (" +
			"id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, company_id bigint unsigned NOT NULL, user_id bigint unsigned NOT NULL," +
			"template_id bigint unsigned DEFAULT NULL, job_position_id bigint unsigned DEFAULT NULL, sent_by bigint unsigned NOT NULL, message text NOT NULL," +
			"status varchar(16) NOT NULL DEFAULT 'sent', contact_shared_at datetime(3) DEFAULT NULL, created_at datetime(3) DEFAULT NULL, updated_at datetime(3) DEFAULT NULL," +
			"KEY idx_scouts_company_created (company_id, created_at), KEY idx_scouts_company_user_created (company_id, user_id, created_at)," +
			"CONSTRAINT fk_scouts_company FOREIGN KEY (company_id) REFERENCES companies (id) ON DELETE CASCADE," +
			"CONSTRAINT fk_scouts_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE) ENGINE=InnoDB",
		"CREATE TABLE scout_send_locks (company_id bigint unsigned NOT NULL, user_id bigint unsigned NOT NULL, PRIMARY KEY (company_id, user_id)," +
			"CONSTRAINT fk_scout_send_locks_company FOREIGN KEY (company_id) REFERENCES companies (id) ON DELETE CASCADE," +
			"CONSTRAINT fk_scout_send_locks_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE) ENGINE=InnoDB",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return db
}

// 日次の残りが1件のとき、同じ企業から別々の学生へ同時に送っても保存は1件だけ。
// 企業単位のロックが無いと、全員が上限未満と数えて上限を超えて保存される。
func TestCreateScoutWithinCooldown_MySQL_別の学生への同時送信でも上限を超えない(t *testing.T) {
	db := realMySQLForScout(t)
	const students = 10
	db.Exec("INSERT INTO companies (id) VALUES (1)")
	for i := range students + 1 {
		db.Exec("INSERT INTO users (id) VALUES (?)", 101+i)
	}
	now := time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC)
	dayStart := now.Add(-3 * time.Hour)
	// 上限 3 のうち 2 件は送信済み（残り1件）
	for i := range 2 {
		db.Exec("INSERT INTO scouts (company_id, user_id, sent_by, message, created_at) VALUES (1, ?, 9, 'x', ?)", 101+students-i, now.Add(-time.Hour))
	}
	quotas := []repository.ScoutQuota{{Since: dayStart, Limit: 3}}

	repo := NewScoutRepository(db)
	var (
		wg               sync.WaitGroup
		mu               sync.Mutex
		saved, exceeded  int
		unexpectedErrors []error
	)
	for i := range students - 1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := &models.Scout{CompanyID: 1, UserID: uint(101 + i), SentBy: 9, Message: "本文", Status: models.ScoutStatusSent}
			_, err := repo.CreateScoutWithinCooldown(context.Background(), s, 24*time.Hour, now, quotas)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				saved++
			case errors.Is(err, repository.ErrScoutQuotaExceeded):
				exceeded++
			default:
				unexpectedErrors = append(unexpectedErrors, err)
			}
		}()
	}
	wg.Wait()
	if len(unexpectedErrors) > 0 {
		t.Fatalf("想定外のエラー（デッドロック等）: %v", unexpectedErrors)
	}
	var total int64
	db.Model(&models.Scout{}).Where("company_id = 1 AND created_at >= ?", dayStart).Count(&total)
	if saved != 1 || exceeded != students-2 || total != 3 {
		t.Fatalf("saved=%d exceeded=%d total=%d（want 1/%d/3）", saved, exceeded, total, students-2)
	}
}
