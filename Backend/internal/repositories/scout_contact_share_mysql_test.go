package repositories

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

// SOCAIAGENT-897: 企業へ返すメールの条件をリポジトリのクエリで強制していることを、実 MySQL で確かめる。
// 条件は「自社のスカウト・承諾済み・同意あり・ゲストでない・退会していない」。
func TestScoutRepository_SharedContactEmails_MySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "scout_contact")
	for _, stmt := range []string{
		`CREATE TABLE users (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			email VARCHAR(255) NOT NULL,
			role VARCHAR(32) NOT NULL DEFAULT 'student',
			allow_scout_visibility TINYINT(1) NOT NULL DEFAULT 1,
			is_guest TINYINT(1) NOT NULL DEFAULT 0,
			withdrawn_at DATETIME(3) NULL
		)`,
		`CREATE TABLE scouts (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			company_id BIGINT UNSIGNED NOT NULL,
			user_id BIGINT UNSIGNED NOT NULL,
			template_id BIGINT UNSIGNED NULL,
			job_position_id BIGINT UNSIGNED NULL,
			sent_by BIGINT UNSIGNED NOT NULL,
			message TEXT NOT NULL,
			status VARCHAR(16) NOT NULL DEFAULT 'sent',
			contact_shared_at DATETIME(3) NULL,
			created_at DATETIME(3) NULL,
			updated_at DATETIME(3) NULL
		)`,
		`CREATE TABLE scout_company_blocks (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			user_id BIGINT UNSIGNED NOT NULL,
			company_id BIGINT UNSIGNED NOT NULL,
			created_at DATETIME(3) NULL
		)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("テーブル作成に失敗: %v", err)
		}
	}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	// 合成データ。1=通常の学生, 2=退会済み, 3=ゲスト, 4=公開オフ, 5=自社をブロック, 6=学生以外
	if err := db.Exec(`INSERT INTO users (id, email, role, allow_scout_visibility, is_guest, withdrawn_at) VALUES
		(1, 'student-1@example.test', 'student', 1, 0, NULL),
		(2, 'student-2@example.test', 'student', 1, 0, ?),
		(3, 'guest-3@example.test', 'student', 1, 1, NULL),
		(4, 'student-4@example.test', 'student', 0, 0, NULL),
		(5, 'student-5@example.test', 'student', 1, 0, NULL),
		(6, 'teacher-6@example.test', 'teacher', 1, 0, NULL)`, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO scout_company_blocks (user_id, company_id) VALUES (5, 10)`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewScoutRepository(db)
	const ownCompany, otherCompany = 10, 20
	type seed struct {
		id      uint
		company uint
		user    uint
		status  string
		shared  bool
	}
	seeds := []seed{
		{101, ownCompany, 1, models.ScoutStatusAccepted, true},   // 開示する
		{102, ownCompany, 1, models.ScoutStatusAccepted, false},  // 同意なし
		{103, ownCompany, 1, models.ScoutStatusViewed, true},     // 未承諾
		{104, ownCompany, 1, models.ScoutStatusDeclined, true},   // 承諾後に辞退
		{105, otherCompany, 1, models.ScoutStatusAccepted, true}, // 他社が同意を得たスカウト
		{106, ownCompany, 2, models.ScoutStatusAccepted, true},   // 退会済み
		{107, ownCompany, 3, models.ScoutStatusAccepted, true},   // ゲスト
		{108, ownCompany, 4, models.ScoutStatusAccepted, true},   // 公開オフ
		{109, ownCompany, 5, models.ScoutStatusAccepted, true},   // 自社をブロック
		{110, ownCompany, 6, models.ScoutStatusAccepted, true},   // 学生以外
		{111, otherCompany, 5, models.ScoutStatusAccepted, true}, // ブロックしていない他社には出る
	}
	ids := make([]uint, 0, len(seeds))
	for _, s := range seeds {
		row := models.Scout{ID: s.id, CompanyID: s.company, UserID: s.user, SentBy: 1, Message: "本文", Status: s.status}
		if s.shared {
			row.ContactSharedAt = &now
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.id)
	}

	got, err := repo.SharedContactEmails(context.Background(), ownCompany, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[101] != "student-1@example.test" {
		t.Fatalf("開示してよいのは scout 101 だけ: %v", got)
	}
	// 他社から見ると、自社の同意済みスカウトでも出ない（自社分 105 だけ）。
	other, err := repo.SharedContactEmails(context.Background(), otherCompany, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 2 || other[105] == "" || other[111] == "" {
		t.Fatalf("他社から見えるのは自社分だけ: %v", other)
	}
	empty, err := repo.SharedContactEmails(context.Background(), ownCompany, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("空指定: %v %v", empty, err)
	}

	t.Run("AcceptForUser は承諾と同意を同じ更新で残す", func(t *testing.T) {
		row := models.Scout{ID: 201, CompanyID: ownCompany, UserID: 1, SentBy: 1, Message: "本文", Status: models.ScoutStatusViewed}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		from := []string{models.ScoutStatusSent, models.ScoutStatusViewed}
		// 他人の user_id では更新できない
		if err := repo.AcceptForUser(context.Background(), 2, 201, from, &now); err == nil {
			t.Fatal("他人のスカウトを承諾できてしまう")
		}
		if err := repo.AcceptForUser(context.Background(), 1, 201, from, &now); err != nil {
			t.Fatal(err)
		}
		saved, err := repo.FindByIDForUser(1, 201)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Status != models.ScoutStatusAccepted || saved.ContactSharedAt == nil || !saved.ContactSharedAt.Equal(now) {
			t.Fatalf("保存結果: status=%s shared=%v", saved.Status, saved.ContactSharedAt)
		}

		row2 := models.Scout{ID: 202, CompanyID: ownCompany, UserID: 1, SentBy: 1, Message: "本文", Status: models.ScoutStatusSent}
		if err := db.Create(&row2).Error; err != nil {
			t.Fatal(err)
		}
		if err := repo.AcceptForUser(context.Background(), 1, 202, from, nil); err != nil {
			t.Fatal(err)
		}
		saved2, _ := repo.FindByIDForUser(1, 202)
		if saved2.Status != models.ScoutStatusAccepted || saved2.ContactSharedAt != nil {
			t.Fatalf("同意なし承諾: status=%s shared=%v", saved2.Status, saved2.ContactSharedAt)
		}
	})
}
