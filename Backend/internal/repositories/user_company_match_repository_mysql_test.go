package repositories

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"Backend/internal/models"
)

// 実 MySQL で、再計算の保存が「今回の企業は upsert・それ以外は段を 0」になり、計算対象が0社でも段を戻すことを確かめる（SOCAIAGENT-850）。
func TestCreateOrUpdateBatch_ResetsTiersMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "ucm_tier")
	if err := db.Exec(`CREATE TABLE user_company_matches (
		id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY,
		user_id bigint unsigned NOT NULL, session_id varchar(255), company_id bigint unsigned NOT NULL,
		job_position_id bigint unsigned NULL, match_score double NOT NULL,
		technical_match double, teamwork_match double, leadership_match double, creativity_match double, stability_match double,
		growth_match double, work_life_match double, challenge_match double, detail_match double, communication_match double,
		matched_axis_count int NOT NULL DEFAULT 0, fit_mismatch_axes varchar(120) NOT NULL DEFAULT '',
		job_matched tinyint(1) NOT NULL DEFAULT 0, preference_tier tinyint NOT NULL DEFAULT 0,
		preference_checks varchar(64) NOT NULL DEFAULT '', match_reason text,
		preference_basis varchar(255) NOT NULL DEFAULT '',
		match_reason_prompt_version varchar(64) NOT NULL DEFAULT '',
		is_viewed tinyint(1) DEFAULT 0, is_favorited tinyint(1) DEFAULT 0, is_applied tinyint(1) DEFAULT 0,
		created_at datetime(3), updated_at datetime(3),
		UNIQUE KEY uniq_user_session_company (user_id, session_id, company_id))`).Error; err != nil {
		t.Fatal(err)
	}
	// 同じセッションの2社（どちらも段3）と、別セッションの1社
	if err := db.Exec(`INSERT INTO user_company_matches (user_id, session_id, company_id, match_score, preference_tier, preference_checks, preference_basis, is_favorited)
		VALUES (1, 's1', 1, 50, 3, 'job=met', 'job=3', 1), (1, 's1', 2, 50, 3, 'job=met', 'job=3', 1), (1, 's2', 1, 50, 3, 'job=met', 'job=3', 0)`).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewUserCompanyMatchRepository(db)
	tiers := func() map[string]int {
		var rows []struct {
			SessionID       string
			CompanyID       uint
			PreferenceTier  int
			PreferenceBasis string
			IsFavorited     bool
		}
		if err := db.Raw("SELECT session_id, company_id, preference_tier, preference_basis, is_favorited FROM user_company_matches").Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, r := range rows {
			if r.SessionID == "s1" && !r.IsFavorited {
				t.Fatalf("お気に入りを消した: company=%d", r.CompanyID)
			}
			// 段を戻した行に、判定に使った値を残さない（SOCAIAGENT-977）
			if r.PreferenceTier == 0 && r.PreferenceBasis != "" {
				t.Fatalf("段を戻した行に basis が残った: %+v", r)
			}
			got[fmt.Sprintf("%s:%d", r.SessionID, r.CompanyID)] = r.PreferenceTier
		}
		return got
	}

	if _, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{{UserID: 1, SessionID: "s1", CompanyID: 1, MatchScore: 70, PreferenceTier: 2, PreferenceBasis: "job=3"}}); err != nil {
		t.Fatal(err)
	}
	if got := tiers(); got["s1:1"] != 2 || got["s1:2"] != 0 || got["s2:1"] != 3 {
		t.Fatalf("今回の企業は段2・外した企業は0・別セッションはそのまま: %v", got)
	}

	if _, err := repo.CreateOrUpdateBatch(1, "s1", nil); err != nil {
		t.Fatal(err)
	}
	if got := tiers(); got["s1:1"] != 0 || got["s2:1"] != 3 {
		t.Fatalf("計算対象が0社でもそのセッションの段は戻す: %v", got)
	}
}
