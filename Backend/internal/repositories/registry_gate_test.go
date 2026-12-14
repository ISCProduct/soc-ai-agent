package repositories_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"Backend/internal/repositories"

	"gorm.io/gorm"
)

// gateExists は、企業 ID の列 col の企業が登記照合済みであることの条件（EXISTS で相関させる形）。
func gateExists(col string) string {
	return "EXISTS (SELECT 1 FROM companies rg WHERE rg.id = " + col + " AND rg.registry_status = 'verified')"
}

// gateCond は、企業の別名 alias に直接書く条件（値を埋め込む形）。
func gateCond(alias string) string { return alias + ".registry_status = 'verified'" }

// gateBound は、companies に値を ? で渡す形の条件（registryGateWhere）。
const gateBound = "companies.registry_status = ?"

var (
	// 条件の直前（開き括弧と空白を除いたあと）が AND か WHERE で終わっていること
	positivePrefix = regexp.MustCompile(`(?:^|\s)(?:AND|WHERE)$`)
	// 条件の直後（閉じ括弧と空白を除いたあと）が OR で始まっていないこと
	orSuffix = regexp.MustCompile(`^OR\b`)
)

// hasPositiveCondition は、q に cond が「AND / WHERE ＋（括弧）＋ cond」の形で入り、後ろに OR が続かないか。
// 部分一致だけだと、NOT EXISTS・NOT (...)・OR・後ろに OR を足して範囲を広げる、のような誤実装でも通るので、
// 条件の前後の語まで確かめる（#2859 のレビュー）。
func hasPositiveCondition(q, cond string) bool {
	for off := 0; ; {
		i := strings.Index(q[off:], cond)
		if i < 0 {
			return false
		}
		i += off
		before := strings.TrimRight(q[:i], " \t\n(")
		after := strings.TrimLeft(q[i+len(cond):], " \t\n)")
		if positivePrefix.MatchString(before) && !orSuffix.MatchString(after) {
			return true
		}
		off = i + 1
	}
}

// 登記照合による企業の表示ゲート（SOCAIAGENT-617）。
// COMPANY_REGISTRY_GATE を有効にしたときだけ、学生向けの経路の全クエリに照合済みの条件が「AND」で入る。
// 無効（既定）のときは条件を足さない（今と同じ表示）。発行されるクエリの本数も固定する。
func TestRegistryGate_StudentFacingQueries(t *testing.T) {
	paths := []struct {
		name    string
		queries int      // 発行されるクエリの本数（すべてに want が入る）
		want    []string // 各クエリに入るべき条件（前の AND・相関する列まで含めて一致させる）
		call    func(db *gorm.DB)
	}{
		{name: "企業一覧（件数と本体）", queries: 2, want: []string{gateBound}, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanyQueryRepository(db).GetCompaniesFiltered(10, 0, "", "", "")
		}},
		{name: "企業詳細", queries: 1, want: []string{gateBound}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetCompanyByID(1)
		}},
		{name: "マッチングの候補", queries: 1, want: []string{gateBound}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyRepository(db).FindAllPublished(10, 0)
		}},
		{name: "マッチング結果", queries: 1, want: []string{gateExists("user_company_matches.company_id")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewUserCompanyMatchRepository(db).FindTopMatchesByUserAndSession(1, "s", 10)
		}},
		{name: "お気に入り", queries: 1, want: []string{gateExists("user_company_matches.company_id")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewUserCompanyMatchRepository(db).FindFavoritedByUser(context.Background(), 1)
		}},
		// 以下は #2851 のレビュー（必須1〜3）で揃えた経路
		{name: "企業検索（件数と本体）", queries: 2, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanySearchRepository(db).Search(context.Background(), repositories.CompanySearchFilter{Limit: 10})
		}},
		{name: "企業検索の職種の絞り込み（件数と本体）", queries: 2, want: []string{gateCond("companies"), gateCond("c")}, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanySearchRepository(db).Search(context.Background(), repositories.CompanySearchFilter{JobCategoryID: 3, Limit: 10})
		}},
		{name: "企業検索の選択肢（業界・職種）", queries: 2, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanySearchRepository(db).SearchOptions(context.Background())
		}},
		// SOCAIAGENT-963 で企業詳細と同じ条件に揃えた経路
		{name: "企業の市場情報", queries: 1, want: []string{gateCond("c")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetMarketInfoByCompanyID(1)
		}},
		{name: "全企業の市場情報", queries: 1, want: []string{gateCond("c")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetAllMarketInfo()
		}},
		{name: "企業の求人一覧", queries: 1, want: []string{gateCond("c")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetJobPositionsByCompany(1)
		}},
		{name: "面接・履歴書・企業研究AIチャットの企業情報（ID）", queries: 1, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByID(1)
		}},
		{name: "面接・履歴書の企業情報（名前）", queries: 1, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByName("テスト社")
		}},
		{name: "企業名の候補", queries: 1, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindAllActiveNames("テ", 20)
		}},
		{name: "面接・履歴書の企業情報（複数ID）", queries: 1, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByIDs([]uint{1, 2})
		}},
		{name: "面接・履歴書の企業情報（法人番号）", queries: 1, want: []string{gateCond("companies")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByCorporateNumber("8000000000001")
		}},
		{name: "面接の職種", queries: 1, want: []string{gateExists("company_job_positions.company_id")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindJobPositionByID(1)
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

				if len(*got) != p.queries {
					t.Fatalf("発行されたクエリの本数 = %d, want %d:\n%s", len(*got), p.queries, strings.Join(*got, "\n"))
				}
				for i, q := range *got {
					if !gate {
						if strings.Contains(q, "registry_status") {
							t.Errorf("ゲートが無効なのにクエリ%d に照合の条件が入っている:\n%s", i, q)
						}
						continue
					}
					for _, cond := range p.want {
						if !hasPositiveCondition(q, cond) {
							t.Errorf("クエリ%d に「AND %s」が入っていない:\n%s", i, cond, q)
						}
					}
				}
			})
		}
	}
}

// 逆向き・取り違えの誤実装を、判定が見分けられること（判定そのもののテスト）。
func TestHasPositiveCondition(t *testing.T) {
	cond := gateExists("company_job_positions.company_id")
	tests := []struct {
		name string
		q    string
		want bool
	}{
		{name: "AND で入る", q: "SELECT * FROM x WHERE a = ? AND " + cond, want: true},
		{name: "括弧で包まれて入る", q: "SELECT * FROM x WHERE a = ? AND (" + cond + ")", want: true},
		{name: "WHERE の直後に入る", q: "SELECT * FROM x WHERE " + cond + " ORDER BY id", want: true},
		{name: "改行のあとに入る", q: "SELECT * FROM x WHERE a = ?\n\t  AND " + cond + "\n)", want: true},
		{name: "後ろに AND が続く", q: "SELECT * FROM x WHERE a = ? AND (" + cond + ") AND b = ?", want: true},
		{name: "NOT EXISTS", q: "SELECT * FROM x WHERE a = ? AND NOT " + cond, want: false},
		{name: "括弧の中の NOT EXISTS", q: "SELECT * FROM x WHERE a = ? AND (NOT " + cond + ")", want: false},
		{name: "NOT で括弧ごと否定（gorm の Not）", q: "SELECT * FROM x WHERE a = ? AND NOT (" + cond + ")", want: false},
		{name: "OR で入る", q: "SELECT * FROM x WHERE a = ? OR " + cond, want: false},
		{name: "後ろに OR を足して範囲を広げる", q: "SELECT * FROM x WHERE a = ? AND " + cond + " OR b = ?", want: false},
		{name: "括弧を閉じたあとに OR", q: "SELECT * FROM x WHERE a = ? AND (" + cond + ") OR b = ?", want: false},
		{name: "相関する列の取り違え", q: "SELECT * FROM x WHERE a = ? AND " + gateExists("company_job_positions.id"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasPositiveCondition(tt.q, cond); got != tt.want {
				t.Fatalf("hasPositiveCondition = %v, want %v", got, tt.want)
			}
		})
	}
}

// 管理画面の一覧・集計は、ゲートを有効にしても絞らない（照合できていない企業を把握して是正するため）。
func TestRegistryGate_AdminQueriesAreNotFiltered(t *testing.T) {
	t.Setenv("COMPANY_REGISTRY_GATE", "true")
	db, got := newCapturingDB(t)

	_, _, _ = repositories.NewCompanyRepository(db).ListActiveFiltered(10, 0, "", "", "", "", "", nil)
	_, _ = repositories.NewCompanyRepository(db).CountPublished()

	if len(*got) == 0 {
		t.Fatal("クエリが1本も発行されていない（検査が空振りしている）")
	}
	for _, q := range *got {
		if strings.Contains(q, "registry_status") {
			t.Fatalf("管理画面の集計まで絞っている:\n%s", q)
		}
	}
}
