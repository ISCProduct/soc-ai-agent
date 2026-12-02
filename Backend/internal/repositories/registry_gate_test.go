package repositories_test

import (
	"context"
	"strings"
	"testing"

	"Backend/internal/repositories"

	"gorm.io/gorm"
)

// 登記照合による企業の表示ゲート（SOCAIAGENT-617）。
// COMPANY_REGISTRY_GATE を有効にしたときだけ、学生向けの経路の全クエリに照合済みの条件が入る。
// 無効（既定）のときは条件を足さない（今と同じ表示）。
func TestRegistryGate_StudentFacingQueries(t *testing.T) {
	const direct = "companies.registry_status = ?"
	const exists = "EXISTS (SELECT 1 FROM companies rg WHERE rg.id = user_company_matches.company_id AND rg.registry_status = 'verified')"
	paths := []struct {
		name  string
		want  string
		calls int // 条件が入るべきクエリの数（先頭から）
		call  func(db *gorm.DB)
	}{
		{name: "企業一覧（件数と本体）", want: direct, calls: 2, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanyQueryRepository(db).GetCompaniesFiltered(10, 0, "", "", "")
		}},
		{name: "企業詳細", want: direct, calls: 1, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetCompanyByID(1)
		}},
		{name: "マッチングの候補", want: direct, calls: 1, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyRepository(db).FindAllPublished(10, 0)
		}},
		{name: "マッチング結果", want: exists, calls: 1, call: func(db *gorm.DB) {
			_, _ = repositories.NewUserCompanyMatchRepository(db).FindTopMatchesByUserAndSession(1, "s", 10)
		}},
		{name: "お気に入り", want: exists, calls: 1, call: func(db *gorm.DB) {
			_, _ = repositories.NewUserCompanyMatchRepository(db).FindFavoritedByUser(context.Background(), 1)
		}},
	}
	for _, gate := range []bool{true, false} {
		for _, p := range paths {
			t.Run(p.name+map[bool]string{true: "/ゲート有効", false: "/ゲート無効"}[gate], func(t *testing.T) {
				if gate {
					t.Setenv("COMPANY_REGISTRY_GATE", "true")
				} else {
					t.Setenv("COMPANY_REGISTRY_GATE", "")
				}
				db, got := newCapturingDB(t)
				p.call(db)

				if len(*got) < p.calls {
					t.Fatalf("発行されたクエリが足りない: %d < %d", len(*got), p.calls)
				}
				for i, q := range (*got)[:p.calls] {
					if has := strings.Contains(q, p.want); has != gate {
						t.Errorf("クエリ%d に照合の条件が入っているか = %v, want %v:\n%s", i, has, gate, q)
					}
				}
			})
		}
	}
}

// 管理画面の一覧・集計は、ゲートを有効にしても絞らない（照合できていない企業を把握して是正するため）。
func TestRegistryGate_AdminQueriesAreNotFiltered(t *testing.T) {
	t.Setenv("COMPANY_REGISTRY_GATE", "true")
	db, got := newCapturingDB(t)

	_, _, _ = repositories.NewCompanyRepository(db).ListActiveFiltered(10, 0, "", "", "", "", "", nil)
	_, _ = repositories.NewCompanyRepository(db).CountPublished()

	for _, q := range *got {
		if strings.Contains(q, "registry_status") {
			t.Fatalf("管理画面の集計まで絞っている:\n%s", q)
		}
	}
}
