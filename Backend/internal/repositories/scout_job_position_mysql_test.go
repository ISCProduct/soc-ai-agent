package repositories

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

// execMigrationFile はマイグレーションの SQL を文ごとに流す（DSN に multiStatements を付けないため）。
func execMigrationFile(t *testing.T, exec func(string) error, pattern string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("../../migrations", pattern))
	if err != nil || len(files) != 1 {
		t.Fatalf("マイグレーションが見つからない: %v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	for stmt := range strings.SplitSeq(strings.Join(lines, "\n"), ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

// SOCAIAGENT-1045: scouts.job_position_id の up/down を本物の MySQL で確かめる。
// 既存の行は NULL のまま、求人の物理削除で NULL に戻り、一覧は論理削除済みの求人を読まない。
func TestScoutJobPositionMigration_MySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "scout_job_position")
	for _, q := range []string{
		"CREATE TABLE companies (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY) ENGINE=InnoDB",
		"CREATE TABLE users (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY) ENGINE=InnoDB",
		// migration 前（000045 + contact_shared_at）の scouts。この処理に関わる列だけ。
		"CREATE TABLE scouts (" +
			"id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, company_id bigint unsigned NOT NULL, user_id bigint unsigned NOT NULL," +
			"template_id bigint unsigned DEFAULT NULL, sent_by bigint unsigned NOT NULL, message text NOT NULL," +
			"status varchar(16) NOT NULL DEFAULT 'sent', contact_shared_at datetime(3) DEFAULT NULL, created_at datetime(3) DEFAULT NULL, updated_at datetime(3) DEFAULT NULL," +
			"CONSTRAINT fk_scouts_company FOREIGN KEY (company_id) REFERENCES companies (id) ON DELETE CASCADE," +
			"CONSTRAINT fk_scouts_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE) ENGINE=InnoDB",
		"CREATE TABLE scout_send_locks (company_id bigint unsigned NOT NULL, user_id bigint unsigned NOT NULL, PRIMARY KEY (company_id, user_id)) ENGINE=InnoDB",
		"CREATE TABLE company_job_positions (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, company_id bigint unsigned NOT NULL," +
			"title varchar(255) NOT NULL, is_active tinyint(1) DEFAULT 1, data_status varchar(20) DEFAULT 'draft'," +
			"created_at datetime(3) NULL, updated_at datetime(3) NULL, deleted_at datetime(3) NULL) ENGINE=InnoDB",
		"INSERT INTO companies (id) VALUES (1)",
		"INSERT INTO users (id) VALUES (101), (102), (103), (104)",
		"INSERT INTO company_job_positions (id, company_id, title, is_active, data_status) VALUES (10, 1, '公開中', 1, 'published'), (11, 1, '消す', 1, 'published'), (12, 1, '論理削除', 1, 'published')",
		// migration 前から有る行
		"INSERT INTO scouts (id, company_id, user_id, sent_by, message) VALUES (1, 1, 104, 9, '既存')",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec := func(q string) error { return db.Exec(q).Error }
	execMigrationFile(t, exec, "*_add_job_position_id_to_scouts.up.sql")

	var existing *uint
	if err := db.Raw("SELECT job_position_id FROM scouts WHERE id = 1").Scan(&existing).Error; err != nil {
		t.Fatal(err)
	}
	if existing != nil {
		t.Fatalf("既存行の job_position_id が NULL でない: %d", *existing)
	}

	repo := NewScoutRepository(db)
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	for i, jobID := range []uint{10, 11, 12} {
		id := jobID
		s := &models.Scout{CompanyID: 1, UserID: uint(101 + i), SentBy: 9, Message: "本文", Status: models.ScoutStatusSent, JobPositionID: &id}
		if _, err := repo.CreateScoutWithinCooldown(context.Background(), s, 24*time.Hour, now.Add(25*time.Hour), nil); err != nil {
			t.Fatalf("保存に失敗: %v", err)
		}
	}
	if err := db.Exec("DELETE FROM company_job_positions WHERE id = 11").Error; err != nil {
		t.Fatalf("物理削除に失敗: %v", err)
	}
	if err := db.Exec("UPDATE company_job_positions SET deleted_at = NOW(3) WHERE id = 12").Error; err != nil {
		t.Fatal(err)
	}

	rows, _, err := repo.ListByCompany(1, 30, 0)
	if err != nil {
		t.Fatalf("一覧に失敗: %v", err)
	}
	byUser := map[uint]models.Scout{}
	for _, r := range rows {
		byUser[r.UserID] = r
	}
	if s := byUser[101]; s.JobPosition == nil || s.JobPosition.Title != "公開中" {
		t.Errorf("公開中の求人を読めていない: %+v", s.JobPosition)
	}
	if s := byUser[102]; s.JobPositionID != nil || s.JobPosition != nil {
		t.Errorf("物理削除で NULL に戻っていない: %v", s.JobPositionID)
	}
	if s := byUser[103]; s.JobPosition != nil {
		t.Errorf("論理削除済みの求人を読んでいる: %+v", s.JobPosition)
	}
	if s := byUser[104]; s.JobPositionID != nil || s.JobPosition != nil {
		t.Errorf("求人なしの既存行に求人が付いている: %v", s.JobPositionID)
	}
	mine, _, err := repo.ListByUser(101, 30, 0)
	if err != nil || len(mine) != 1 || mine[0].JobPosition == nil {
		t.Errorf("学生側の一覧で求人を読めていない: %v", err)
	}

	execMigrationFile(t, exec, "*_add_job_position_id_to_scouts.down.sql")
	var n int
	if err := db.Raw("SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'scouts' AND COLUMN_NAME = 'job_position_id'").Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("down 後も job_position_id が残っている")
	}
	var count int
	if err := db.Raw("SELECT COUNT(*) FROM scouts").Scan(&count).Error; err != nil || count != 4 {
		t.Fatalf("down で行が消えた: %d %v", count, err)
	}
}
