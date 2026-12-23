package repositories_test

// #1203 無認証の公開APIが審査前のゲスト投稿企業を返さないことを検証する。
//
// /company-entry は無認証で投稿でき（honeypot とレート制限のみ）、
// 作られる企業は draft で始まる。審査前にそのまま公開APIへ出ると、
// 任意の内容の企業を作って即座に学生へ露出させられる。
//
// 企業一覧だけ塞いでも、relations / market-info は Preload で
// models.Company を丸ごと返すため隣から読めてしまう。
// また /companies/web-search と /companies/validate、面接・履歴書の企業ブリーフは
// 管理画面用の CompanyRepository を経由するので別に塞ぐ必要がある。
// 公開境界の全経路を1つのテストで押さえる。
//
// 「company_entry_submissions という文字列が SQL に出る」だけの検査では、
// 結合キーの取り違え・条件の反転・端点の取りこぼしを検出できない
// （実際にそれらの変異がテストをすり抜けた）。ここでは生成SQL全体を突き合わせる。

import (
	"strings"
	"testing"

	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// capturingMatcher は発行されたSQLを記録し、常にマッチする。
type capturingMatcher struct{ got *[]string }

func (m capturingMatcher) Match(expectedSQL, actualSQL string) error {
	*m.got = append(*m.got, normalizeSQL(actualSQL))
	return nil
}

// normalizeSQL は改行・連続空白を1つの空白に潰し、golden 比較を安定させる。
func normalizeSQL(s string) string { return strings.Join(strings.Fields(s), " ") }

func newCapturingDB(t *testing.T) (*gorm.DB, *[]string) {
	t.Helper()
	got := &[]string{}
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(capturingMatcher{got: got}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	// 発行されるクエリ数は経路によって異なるので、多めに用意して空行を返す。
	for range 8 {
		mock.ExpectQuery("").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	return db, got
}

// guard は #1203 のガード条件。cols は企業IDを持つ列。
//
// この文字列そのものが検査対象。
//   - 条件が NOT EXISTS であること（反転すると未審査企業「だけ」を返す）
//   - 却下済み(is_active=false)も除くこと
//   - relations では端点4本すべてを見ること（1本でも漏れると素通りする）
//   - companies.is_guest_entry を見ていること（#1409）
//   - company_entry_submissions 側の条件も残っていること（#1409）
//
// #1409 で判定の主体を company_entry_submissions の行の有無から
// companies.is_guest_entry へ移した。投稿行が消えると「ゲスト投稿ではない」と
// 判定され、審査前の企業が未認証の公開APIへ出ていた（fail-open）。
// 埋め漏れや、フラグを立てない経路が後から増えたときに備えて、
// 投稿行側の条件も OR で残してある。
//
// 端点が複数あるときは、列ごとの NOT EXISTS を AND でつないで括弧で囲む（SOCAIAGENT-1028）。
// c.id IN (端点...) の形は companies を主キーで引けず、関係一覧が遅くなる。
func guard(cols ...string) string {
	return perColumn(cols, func(col string) string {
		return `NOT EXISTS ( SELECT 1 FROM companies c
		WHERE c.id = ` + col + `
		AND (c.data_status <> 'published' OR c.is_active = false)
		AND ( c.is_guest_entry = true
		OR EXISTS (SELECT 1 FROM company_entry_submissions s WHERE s.company_id = c.id) ) )`
	})
}

// inactiveGuard は停止中の企業を端点に持つ行を除く条件。形は guard と同じく列ごと。
func inactiveGuard(cols ...string) string {
	return perColumn(cols, func(col string) string {
		return `NOT EXISTS (SELECT 1 FROM companies c WHERE c.id = ` + col + ` AND c.is_active = false)`
	})
}

func perColumn(cols []string, cond func(col string) string) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = cond(c)
	}
	if len(parts) == 1 {
		return normalizeSQL(parts[0])
	}
	return normalizeSQL("(" + strings.Join(parts, " AND ") + ")")
}

// publishedCompanyGuard は「企業が掲載承認済みで有効」を要求する条件。
//
// guard() はゲスト投稿企業（company_entry_submissions に行がある企業）にしか
// 効かない。通常経路で作られた draft 企業は素通りするため、未認証の
// GET /api/companies/:id/job-positions から掲載承認前の求人が読めていた。
// 企業一覧・マッチングが使う FindAllPublished と同じ条件に揃えてある。
func publishedCompanyGuard(col string) string {
	return normalizeSQL(`EXISTS ( SELECT 1 FROM companies c
		WHERE c.id = ` + col + `
		AND c.is_active = true
		AND c.data_status = 'published'
		AND c.deleted_at IS NULL )`)
}

func TestPublicCompanyEndpoints_ExcludeUnreviewedGuestEntries(t *testing.T) {
	relationGuard := guard("parent_id", "child_id", "from_id", "to_id")
	companyGuard := guard("companies.id")
	marketGuard := guard("company_id")
	publishedCompanyGuard := publishedCompanyGuard("company_job_positions.company_id")

	tests := []struct {
		name string
		call func(db *gorm.DB)
		want []string // 発行される各クエリに含まれていなければならないガード
	}{
		{name: "企業一覧", want: []string{companyGuard, companyGuard}, call: func(db *gorm.DB) {
			_, _, _ = repositories.NewCompanyQueryRepository(db).GetCompaniesFiltered(10, 0, "", "", "")
		}},
		{name: "企業詳細", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetCompanyByID(1)
		}},
		{name: "企業ごとの相関関係", want: []string{relationGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetByCompanyID(1)
		}},
		{name: "全相関関係", want: []string{relationGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetAll()
		}},
		{name: "企業ごとの市場情報", want: []string{marketGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetMarketInfoByCompanyID(1)
		}},
		{name: "全市場情報", want: []string{marketGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetAllMarketInfo()
		}},
		// 求人一覧だけはガードを強めてある。ゲスト投稿かどうかに関わらず、
		// 企業が掲載承認されるまで求人を出さない（publishedCompanyGuard 参照）。
		{name: "企業の求人一覧", want: []string{publishedCompanyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyQueryRepository(db).GetJobPositionsByCompany(1)
		}},
		// #1203 レビュー指摘: 以下3つは CompanyRepository を直接使っており素通りしていた。
		{name: "企業名サジェスト(web-search)", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindAllActiveNames("あ", 20)
		}},
		{name: "企業実在確認(validate)", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByName("あ")
		}},
		{name: "面接・履歴書の企業ブリーフ", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByID(1)
		}},
		// #1636-5: 埋め込みで継承するとガード無しになる参照系。
		{name: "公開リポジトリの複数ID取得", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByIDs([]uint{1, 2})
		}},
		{name: "公開リポジトリの法人番号取得", want: []string{companyGuard}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindByCorporateNumber("1234567890123")
		}},
		{name: "公開リポジトリの職種取得", want: []string{guard("company_job_positions.company_id")}, call: func(db *gorm.DB) {
			_, _ = repositories.NewCompanyPublicRepository(db).FindJobPositionByID(1)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name+"がゲスト投稿の未審査企業を除く", func(t *testing.T) {
			db, got := newCapturingDB(t)
			tt.call(db)

			require.Len(t, *got, len(tt.want), "発行クエリ数が想定と異なる: %v", *got)
			for i, want := range tt.want {
				require.Contains(t, (*got)[i], want,
					"審査前のゲスト投稿を除く条件がSQLに無い、または条件が書き換わっている")
			}
		})
	}
}

// ガード条件が data_status='published' を例外にしていること。
// 管理者が公開した企業は、ゲスト投稿由来でも表示されなければならない。
// 相関関係の一覧は、停止中の企業を端点に持つ行も除く（相関図で開けない企業を選ばせない）。
func TestCompanyRelations_ExcludeInactiveCompanies(t *testing.T) {
	want := inactiveGuard("parent_id", "child_id", "from_id", "to_id")
	for name, call := range map[string]func(db *gorm.DB){
		"全相関関係":     func(db *gorm.DB) { _, _ = repositories.NewCompanyQueryRepository(db).GetAll() },
		"企業ごとの相関関係": func(db *gorm.DB) { _, _ = repositories.NewCompanyQueryRepository(db).GetByCompanyID(1) },
	} {
		t.Run(name, func(t *testing.T) {
			db, got := newCapturingDB(t)
			call(db)
			require.NotEmpty(t, *got)
			require.Contains(t, (*got)[0], want)
		})
	}
}

func TestGuestEntryGuard_AllowsPublished(t *testing.T) {
	db, got := newCapturingDB(t)
	_, _ = repositories.NewCompanyQueryRepository(db).GetCompanyByID(1)

	require.Len(t, *got, 1)
	require.Contains(t, (*got)[0], "c.data_status <> 'published'",
		"published を例外にする条件が無い。管理者が公開しても表示されなくなる")
}

// 関係一覧のガードは端点ごとに c.id = <列> で companies を引くこと（SOCAIAGENT-1028）。
// c.id IN (parent_id, child_id, from_id, to_id) の形に戻ると、関係1行ごとに companies を
// 主キーで引けなくなり、無認証の /api/companies/relations が企業数に比例して重くなる。
// 端点が1本でも条件から漏れると、その端点から審査前・停止中の企業が出る。
func TestCompanyRelations_GuardsUsePrimaryKeyPerEndpoint(t *testing.T) {
	for name, call := range map[string]func(db *gorm.DB){
		"全相関関係":     func(db *gorm.DB) { _, _ = repositories.NewCompanyQueryRepository(db).GetAll() },
		"企業ごとの相関関係": func(db *gorm.DB) { _, _ = repositories.NewCompanyQueryRepository(db).GetByCompanyID(1) },
	} {
		t.Run(name, func(t *testing.T) {
			db, got := newCapturingDB(t)
			call(db)
			require.NotEmpty(t, *got)
			sql := (*got)[0]
			require.NotContains(t, sql, "c.id IN", "端点をまとめた IN に戻っている。主キーで引けなくなる")
			for _, col := range []string{"parent_id", "child_id", "from_id", "to_id"} {
				// ゲスト投稿のガードと停止中のガードで、端点ごとに1回ずつ。
				require.Equal(t, 2, strings.Count(sql, "c.id = "+col+" "), "端点 %s の条件が想定の数ではない", col)
			}
			require.Equal(t, 4, strings.Count(sql, "company_entry_submissions"),
				"ゲスト投稿のガードが端点4本それぞれに入っていない")
		})
	}
}
