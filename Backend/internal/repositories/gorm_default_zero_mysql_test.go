package repositories

import (
	"os"
	"strings"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-959・960: GORM の default タグがあると、Create のとき false・0（ゼロ値）が既定値に置き換わる。
// 企業（is_active・is_provisional）、クロール定義（schedule_day・is_active）、企業の重視度（10軸）で、
// 指定した false・0 がそのまま保存されることを実 MySQL で確かめる。
//
// テーブルはモデルから作り（使い捨てのデータベースの中だけ）、本番のマイグレーションと同じ DEFAULT を付け直す。
// DB に DEFAULT があっても、アプリが値を明示して INSERT すれば指定どおりになることを見るため。
func TestGormDefaultZeroMySQL_指定したfalseと0を保存できる(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "gorm_default_zero")
	if err := db.AutoMigrate(&models.Company{}, &models.CompanyJobPosition{}, &models.CompanyWeightProfile{}, &models.CrawlSource{}); err != nil {
		t.Fatalf("テーブルの作成に失敗: %v", err)
	}
	axes := []string{"technical_orientation", "teamwork_orientation", "leadership_orientation", "creativity_orientation",
		"stability_orientation", "growth_orientation", "work_life_balance", "challenge_seeking", "detail_orientation", "communication_skill"}
	defaults := []string{
		"ALTER TABLE companies ALTER COLUMN is_active SET DEFAULT 1",
		"ALTER TABLE companies ALTER COLUMN is_provisional SET DEFAULT 1",
		"ALTER TABLE crawl_sources ALTER COLUMN is_active SET DEFAULT 1",
		"ALTER TABLE crawl_sources ALTER COLUMN schedule_day SET DEFAULT 1",
	}
	for _, a := range axes {
		defaults = append(defaults, "ALTER TABLE company_weight_profiles ALTER COLUMN "+a+" SET DEFAULT 50")
	}
	for _, q := range defaults {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	companies := NewCompanyRepository(db)

	t.Run("企業：無効・仮登録でない", func(t *testing.T) {
		c := &models.Company{Name: "無効の企業", IsActive: false, IsProvisional: false, IsVerified: true}
		if err := companies.Create(c); err != nil {
			t.Fatal(err)
		}
		var got models.Company
		if err := db.First(&got, c.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.IsActive || got.IsProvisional || !got.IsVerified {
			t.Fatalf("有効=%v 仮登録=%v 認証済み=%v, want false false true", got.IsActive, got.IsProvisional, got.IsVerified)
		}
		if c.IsActive || c.IsProvisional {
			t.Fatalf("保存のあと構造体が書き換わった: 有効=%v 仮登録=%v", c.IsActive, c.IsProvisional)
		}
	})

	t.Run("企業：有効・仮登録（true も保存できる）", func(t *testing.T) {
		c := &models.Company{Name: "有効の企業", IsActive: true, IsProvisional: true}
		if err := companies.Create(c); err != nil {
			t.Fatal(err)
		}
		var got models.Company
		if err := db.First(&got, c.ID).Error; err != nil {
			t.Fatal(err)
		}
		if !got.IsActive || !got.IsProvisional {
			t.Fatalf("有効=%v 仮登録=%v, want true true", got.IsActive, got.IsProvisional)
		}
	})

	t.Run("クロール定義：日曜・無効", func(t *testing.T) {
		src := &models.CrawlSource{Name: "週次", TargetType: "company", ScheduleType: "weekly", ScheduleDay: 0, ScheduleTime: "03:00", IsActive: false}
		if err := NewCrawlRepository(db).CreateSource(src); err != nil {
			t.Fatal(err)
		}
		got, err := NewCrawlRepository(db).GetSource(src.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ScheduleDay != 0 || got.IsActive {
			t.Fatalf("曜日=%d 有効=%v, want 0 false", got.ScheduleDay, got.IsActive)
		}
	})

	t.Run("重視度：0 の軸は 0 のまま（新規作成）", func(t *testing.T) {
		owner := &models.Company{Name: "重視度の企業", IsActive: true}
		if err := companies.Create(owner); err != nil {
			t.Fatal(err)
		}
		p := &models.CompanyWeightProfile{
			CompanyID:            owner.ID,
			TechnicalOrientation: 0, TeamworkOrientation: 100, LeadershipOrientation: 0, CreativityOrientation: 30,
			StabilityOrientation: 0, GrowthOrientation: 70, WorkLifeBalance: 0, ChallengeSeeking: 0,
			DetailOrientation: 0, CommunicationSkill: 0,
		}
		if err := companies.CreateOrUpdateWeightProfile(p); err != nil {
			t.Fatal(err)
		}
		var got models.CompanyWeightProfile
		if err := db.First(&got, p.ID).Error; err != nil {
			t.Fatal(err)
		}
		gotAxes := []int{got.TechnicalOrientation, got.TeamworkOrientation, got.LeadershipOrientation, got.CreativityOrientation,
			got.StabilityOrientation, got.GrowthOrientation, got.WorkLifeBalance, got.ChallengeSeeking, got.DetailOrientation, got.CommunicationSkill}
		want := []int{0, 100, 0, 30, 0, 70, 0, 0, 0, 0}
		for i := range want {
			if gotAxes[i] != want[i] {
				t.Fatalf("重視度 = %v, want %v", gotAxes, want)
			}
		}
	})
}
