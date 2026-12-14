package admin_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/repositories"
)

// SOCAIAGENT-955: 管理ダッシュボードのユーザー一覧の並び替えは、1ページ分ではなく絞り込み後の全員を対象にする。
// 実際の MySQL に複数ページ分の学生・セッション・レポートを入れ、本物のリポジトリでページをまたいだ順番を確かめる。
// 期待する順番は、一覧が返す avg_score / session_count（Go の avgScoresJSON で計算した値）から組み立てるので、
// SQL 側の平均の定義が avgScoresJSON とずれていれば順番が食い違って落ちる。

func openDashboardSortMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	require.NoError(t, err)
	cfg.DBName = ""
	adminDB, err := sql.Open("mysql", cfg.FormatDSN())
	require.NoError(t, err)
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("dash_sort_955_%x", suffix)
	_, err = adminDB.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = adminDB.Exec("DROP DATABASE `" + name + "`")
		_ = adminDB.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）。
	// interview_reports.scores_json はモデルでも本番と同じ json 型。
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.School{}, &models.InterviewSession{}, &models.InterviewReport{}))
	return db
}

type dashSortSeed struct {
	schoolA uint
}

// seedDashboardSort は担当校 A に 12 人（うち1人は退会済みで出てこない）、別の学校 B に高得点の 3 人を入れる。
// スコアには、数値以外の値・入れ子・配列・null・空オブジェクト・未終了や削除済みのセッションを混ぜる。
func seedDashboardSort(t *testing.T, db *gorm.DB) dashSortSeed {
	t.Helper()
	schoolA := models.School{OrganizationID: 1, Name: "学校A"}
	schoolB := models.School{OrganizationID: 1, Name: "学校B"}
	require.NoError(t, db.Create(&schoolA).Error)
	require.NoError(t, db.Create(&schoolB).Error)

	base := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	type sess struct {
		status  string
		deleted bool
		scores  *string // nil はレポートなし
	}
	s := func(v string) *string { return &v }
	fin := func(scores *string) sess { return sess{status: "finished", scores: scores} }

	// 登録順（created_at）はスコア順とわざとずらす。
	students := []struct {
		school    uint
		withdrawn bool
		created   int // base からの時間
		sessions  []sess
	}{
		{schoolA.ID, false, 0, []sess{fin(s(`{"a":1,"b":2}`))}},                                   // 1.5
		{schoolA.ID, false, 1, []sess{fin(s(`{"a":4,"b":"5","c":true,"d":{"x":100},"e":null}`))}}, // 数値は a だけ → 4
		{schoolA.ID, false, 2, nil}, // セッションなし
		{schoolA.ID, false, 3, []sess{fin(s(`{"a":5}`)), fin(s(`{"a":1}`)), fin(s(`{"a":3}`))}},          // 3、回数3
		{schoolA.ID, false, 4, []sess{fin(s(`[5,5]`)), fin(s(`null`)), fin(s(`{}`)), fin(nil)}},          // 数値なし → スコアなし、回数4
		{schoolA.ID, false, 5, []sess{fin(s(`{"a":2.5,"b":3.5}`))}},                                      // 3（4番目と同点 → id 順）
		{schoolA.ID, false, 6, []sess{{status: "in_progress", scores: s(`{"a":5}`)}, fin(s(`{"a":2}`))}}, // 未終了は数えない → 2、回数1
		{schoolA.ID, false, 7, []sess{{status: "finished", deleted: true, scores: s(`{"a":5}`)}}},        // 削除済みのみ → スコアなし、回数0
		{schoolA.ID, false, 8, []sess{fin(s(`{"a":4.5}`)), fin(s(`{"a":3.5}`))}},                         // 4（2番目と同点）
		{schoolA.ID, false, 9, []sess{fin(s(`{"a":0}`))}},                                                // 0
		{schoolA.ID, false, 10, []sess{fin(s(`{"a":2}`)), fin(s(`{"a":2}`))}},                            // 2、回数2
		{schoolA.ID, false, 11, []sess{fin(s(`{"x":"高い"}`)), fin(s(`{"a":3.25}`))}},                      // 文字列だけのレポートは平均に入れない → 3.25
		{schoolA.ID, true, 12, []sess{fin(s(`{"a":5}`))}},                                                // 退会済み
		{schoolB.ID, false, 13, []sess{fin(s(`{"a":5}`))}},                                               // 別の学校
		{schoolB.ID, false, 14, []sess{fin(s(`{"a":5}`))}},
		{schoolB.ID, false, 15, []sess{fin(s(`{"a":5}`)), fin(s(`{"a":5}`)), fin(s(`{"a":5}`)), fin(s(`{"a":5}`)), fin(s(`{"a":5}`))}},
	}
	for i, st := range students {
		schoolID := st.school
		u := models.User{
			OrganizationID: 1, SchoolID: &schoolID, Email: fmt.Sprintf("s%02d@example.com", i), Name: fmt.Sprintf("学生%02d", i),
			Role: models.UserRoleStudent, CreatedAt: base.Add(time.Duration(st.created) * time.Hour),
		}
		if st.withdrawn {
			w := base.Add(100 * time.Hour)
			u.WithdrawnAt = &w
		}
		require.NoError(t, db.Create(&u).Error)
		for _, se := range st.sessions {
			ended := base.Add(200 * time.Hour)
			row := models.InterviewSession{UserID: u.ID, Status: se.status, EndedAt: &ended}
			require.NoError(t, db.Create(&row).Error)
			if se.deleted {
				require.NoError(t, db.Delete(&row).Error)
			}
			if se.scores != nil {
				require.NoError(t, db.Exec("INSERT INTO interview_reports (session_id, scores_json) VALUES (?, ?)", row.ID, *se.scores).Error)
			}
		}
	}
	// レポートの行はあるが scores_json が SQL の NULL のセッション（id 順で 5 番目の学生に付ける）
	var fifth models.User
	require.NoError(t, db.Where("email = ?", "s04@example.com").First(&fifth).Error)
	nullRow := models.InterviewSession{UserID: fifth.ID, Status: "finished"}
	require.NoError(t, db.Create(&nullRow).Error)
	require.NoError(t, db.Exec("INSERT INTO interview_reports (session_id, scores_json) VALUES (?, NULL)", nullRow.ID).Error)

	return dashSortSeed{schoolA: schoolA.ID}
}

type dashSortRow struct {
	UserID       uint      `json:"user_id"`
	RegisteredAt time.Time `json:"registered_at"`
	SessionCount int64     `json:"session_count"`
	AvgScore     *float64  `json:"avg_score"`
}

func TestAdminDashboard_ListUsers_SortsAcrossPagesMySQL(t *testing.T) {
	db := openDashboardSortMySQL(t)
	seed := seedDashboardSort(t, db)
	ctrl := admincontrollers.NewAdminDashboardController(
		repositories.NewUserRepository(db),
		repositories.NewInterviewSessionRepository(db),
		repositories.NewInterviewReportRepository(db),
	)

	call := func(t *testing.T, query string) (int, []dashSortRow, int64) {
		t.Helper()
		req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users?"+query, nil), &seed.schoolA)
		rec := httptest.NewRecorder()
		if err := ctrl.ListUsers(testsupport.NewCtx(req, rec)); err != nil {
			var he *echo.HTTPError
			require.ErrorAs(t, err, &he)
			return he.Code, nil, 0
		}
		var body struct {
			Users []dashSortRow `json:"users"`
			Total int64         `json:"total"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return rec.Code, body.Users, body.Total
	}

	// 担当校の全員（12人）を1回で取り、Go 側で計算した値を基準にする。
	status, all, total := call(t, "limit=100")
	require.Equal(t, http.StatusOK, status)
	require.Len(t, all, 12, "退会済みと別の学校の学生は出ない")
	require.EqualValues(t, 12, total)

	// テストデータが狙いどおりの値になっていること（数値以外の値・未終了・削除済みを数えていない）
	byID := slices.Clone(all)
	slices.SortFunc(byID, func(a, b dashSortRow) int { return int(a.UserID) - int(b.UserID) })
	var avgs []any
	for _, r := range byID {
		if r.AvgScore == nil {
			avgs = append(avgs, nil)
		} else {
			avgs = append(avgs, *r.AvgScore)
		}
	}
	require.Equal(t, []any{1.5, 4.0, nil, 3.0, nil, 3.0, 2.0, nil, 4.0, 0.0, 2.0, 3.25}, avgs, "平均スコア")

	expected := map[string]func(a, b dashSortRow) int{
		"registered_desc": func(a, b dashSortRow) int {
			if c := b.RegisteredAt.Compare(a.RegisteredAt); c != 0 {
				return c
			}
			return int(b.UserID) - int(a.UserID)
		},
		"avg_score_desc": func(a, b dashSortRow) int { return cmpScore(a, b, true) },
		"avg_score_asc":  func(a, b dashSortRow) int { return cmpScore(a, b, false) },
		"session_count_desc": func(a, b dashSortRow) int {
			if a.SessionCount != b.SessionCount {
				if a.SessionCount > b.SessionCount {
					return -1
				}
				return 1
			}
			return int(a.UserID) - int(b.UserID)
		},
	}
	for sort, cmp := range expected {
		t.Run(sort, func(t *testing.T) {
			want := slices.Clone(all)
			slices.SortStableFunc(want, cmp)

			var got []dashSortRow
			for page := 1; page <= 3; page++ {
				status, rows, total := call(t, fmt.Sprintf("sort=%s&limit=5&page=%d", sort, page))
				require.Equal(t, http.StatusOK, status)
				require.EqualValues(t, 12, total)
				got = append(got, rows...)
			}
			assert.Equal(t, ids(want), ids(got), "ページをまたいだ並び順")
			// 各行の値も1回取りの結果と一致する（ページを分けても同じ値になる）
			assert.ElementsMatch(t, all, got)
		})
	}

	t.Run("許可外の並び順は400", func(t *testing.T) {
		for _, bad := range []string{"name_asc", "avg_score", "users.id"} {
			status, _, _ := call(t, "sort="+bad)
			assert.Equal(t, http.StatusBadRequest, status, bad)
		}
	})
}

// cmpScore はスコアなしを最後にし、同じスコアは id の小さい順にする。
func cmpScore(a, b dashSortRow, desc bool) int {
	switch {
	case a.AvgScore == nil && b.AvgScore == nil:
		return int(a.UserID) - int(b.UserID)
	case a.AvgScore == nil:
		return 1
	case b.AvgScore == nil:
		return -1
	}
	if *a.AvgScore != *b.AvgScore {
		less := *a.AvgScore < *b.AvgScore
		if less != desc {
			return -1
		}
		return 1
	}
	return int(a.UserID) - int(b.UserID)
}

func ids(rows []dashSortRow) []uint {
	out := make([]uint, len(rows))
	for i, r := range rows {
		out[i] = r.UserID
	}
	return out
}
