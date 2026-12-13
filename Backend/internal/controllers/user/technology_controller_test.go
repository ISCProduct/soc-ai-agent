package user_test

// 技術のマスター検索と、学生の技術の3段階自己評価の登録（SOCAIAGENT-920）のテスト。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"Backend/internal/controllers/testsupport"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/middleware"
	"Backend/internal/repositories"
	"Backend/internal/services/technology"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	selectTechnologies    = regexp.QuoteMeta("SELECT * FROM `technologies`")
	countTechnologies     = regexp.QuoteMeta("SELECT count(*) FROM `technologies` WHERE id IN")
	deleteUserTechnology  = regexp.QuoteMeta("DELETE FROM `user_technologies` WHERE user_id = ?")
	insertUserTechnology  = regexp.QuoteMeta("INSERT INTO `user_technologies`")
	selectUserTechnologys = regexp.QuoteMeta("SELECT ut.technology_id, t.name, t.category, ut.level FROM user_technologies AS ut JOIN technologies AS t ON t.id = ut.technology_id WHERE ut.user_id = ?")
)

func newTechnologyController(t *testing.T) (*usercontrollers.TechnologyController, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return usercontrollers.NewTechnologyController(technology.NewService(repositories.NewTechnologyRepository(db))), mock
}

func withCompanyUserID(r *http.Request, id uint) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), middleware.CompanyUserIDContextKey, id))
}

func techRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "name", "aliases", "category"}).
		AddRow(7, "Go", "golang", "language").
		AddRow(8, "Django", "", "framework")
}

func TestTechnologyList(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		auth      func(*http.Request) *http.Request
		wantLimit int // 0 なら SQL を呼ばない
		want      int
	}{
		{"未認証は401", "", func(r *http.Request) *http.Request { return r }, 0, http.StatusUnauthorized},
		{"学生は検索できる", "?q=go", func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, technology.DefaultSearchLimit, http.StatusOK},
		{"企業も検索できる", "?q=go", func(r *http.Request) *http.Request { return withCompanyUserID(r, 3) }, technology.DefaultSearchLimit, http.StatusOK},
		{"limit は上限に丸める", "?limit=1000", func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, technology.MaxSearchLimit, http.StatusOK},
		{"limit が数でなければ400", "?limit=abc", func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, 0, http.StatusBadRequest},
		{"検索語が長すぎれば400", "?q=" + strings.Repeat("a", 51), func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, 0, http.StatusBadRequest},
		{"全角50文字は通す（バイトでなく文字で数える）", "?q=" + url.QueryEscape(strings.Repeat("あ", 50)), func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, technology.DefaultSearchLimit, http.StatusOK},
		{"前後の空白は数えない", "?q=" + url.QueryEscape(" "+strings.Repeat("a", 50)+" "), func(r *http.Request) *http.Request { return testsupport.WithUserID(r, 1) }, technology.DefaultSearchLimit, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, mock := newTechnologyController(t)
			if tt.wantLimit > 0 {
				mock.ExpectQuery(selectTechnologies).WillReturnRows(techRows())
			}
			req := tt.auth(httptest.NewRequest(http.MethodGet, "/api/technologies"+tt.query, nil))
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, c.List, testsupport.NewCtx(req, rec), tt.want)
			assert.NoError(t, mock.ExpectationsWereMet())
			if tt.want != http.StatusOK {
				return
			}
			var body struct {
				Items []map[string]any `json:"items"`
			}
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Len(t, body.Items, 2)
			assert.Equal(t, "Go", body.Items[0]["name"])
			assert.NotContains(t, body.Items[0], "aliases", "別名は画面に返さない")
		})
	}
}

func TestTechnologyListPassesClampedLimit(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectQuery(regexp.QuoteMeta("ORDER BY name LIMIT ?")).WithArgs(technology.MaxSearchLimit).WillReturnRows(techRows())
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/technologies?limit=1000", nil), 1)
	testsupport.AssertStatus(t, c.List, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func putTechRequest(body string, userID uint) *http.Request {
	req := httptest.NewRequest(http.MethodPut, "/api/users/me/technologies", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if userID != 0 {
		req = testsupport.WithUserID(req, userID)
	}
	return req
}

func TestPutMyTechnologiesRejects(t *testing.T) {
	tests := []struct {
		name string
		body string
		user uint
		want int
	}{
		{"未認証は401", `[]`, 0, http.StatusUnauthorized},
		{"レベル4は422", `[{"technology_id":7,"level":4}]`, 9, http.StatusUnprocessableEntity},
		{"レベル0は422", `[{"technology_id":7,"level":0}]`, 9, http.StatusUnprocessableEntity},
		{"レベル未指定は422", `[{"technology_id":7}]`, 9, http.StatusUnprocessableEntity},
		{"重複は422", `[{"technology_id":7,"level":1},{"technology_id":7,"level":2}]`, 9, http.StatusUnprocessableEntity},
		{"null は全削除と区別できないので400", `null`, 9, http.StatusBadRequest},
		{"空の本文は400", ``, 9, http.StatusBadRequest},
		{"配列でない本文は400", `{"technology_id":7,"level":1}`, 9, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, mock := newTechnologyController(t)
			testsupport.AssertStatus(t, c.PutMine, testsupport.NewCtx(putTechRequest(tt.body, tt.user), httptest.NewRecorder()), tt.want)
			// どれも DB に触れずに弾く（sqlmock は予期しないクエリで失敗する）。
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestPutMyTechnologiesUnknownTechnology(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectQuery(countTechnologies).WithArgs(uint(7), uint(999)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	testsupport.AssertStatus(t, c.PutMine,
		testsupport.NewCtx(putTechRequest(`[{"technology_id":7,"level":1},{"technology_id":999,"level":2}]`, 9), httptest.NewRecorder()),
		http.StatusUnprocessableEntity)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPutMyTechnologiesReplaces(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectQuery(countTechnologies).WithArgs(uint(7), uint(8)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectBegin()
	mock.ExpectExec(deleteUserTechnology).WithArgs(uint(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	// 保存する行の中身（本人のID・技術ID・選んだレベル）を確かめる。応答はモックの SELECT なので、それだけでは見えない。
	mock.ExpectExec(insertUserTechnology).
		WithArgs(uint(9), uint(7), 2, sqlmock.AnyArg(), sqlmock.AnyArg(), uint(9), uint(8), 3, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 2))
	mock.ExpectCommit()
	mock.ExpectQuery(selectUserTechnologys).WithArgs(uint(9)).
		WillReturnRows(sqlmock.NewRows([]string{"technology_id", "name", "category", "level"}).
			AddRow(8, "Django", "framework", 3).AddRow(7, "Go", "language", 2))

	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.PutMine,
		testsupport.NewCtx(putTechRequest(`[{"technology_id":7,"level":2},{"technology_id":8,"level":3}]`, 9), rec),
		http.StatusOK)
	assert.NoError(t, mock.ExpectationsWereMet())
	assert.JSONEq(t, `{"items":[
		{"technology_id":8,"name":"Django","category":"framework","level":3},
		{"technology_id":7,"name":"Go","category":"language","level":2}]}`, rec.Body.String())
}

func TestPutMyTechnologiesEmptyDeletesAll(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectBegin()
	mock.ExpectExec(deleteUserTechnology).WithArgs(uint(9)).WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectCommit()
	mock.ExpectQuery(selectUserTechnologys).WithArgs(uint(9)).
		WillReturnRows(sqlmock.NewRows([]string{"technology_id", "name", "category", "level"}))

	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.PutMine, testsupport.NewCtx(putTechRequest(`[]`, 9), rec), http.StatusOK)
	assert.NoError(t, mock.ExpectationsWereMet())
	assert.JSONEq(t, `{"items":[]}`, rec.Body.String())
}

func TestGetMyTechnologies(t *testing.T) {
	t.Run("未認証は401", func(t *testing.T) {
		c, mock := newTechnologyController(t)
		req := httptest.NewRequest(http.MethodGet, "/api/users/me/technologies", nil)
		testsupport.AssertStatus(t, c.GetMine, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusUnauthorized)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("本人の技術だけを返す", func(t *testing.T) {
		c, mock := newTechnologyController(t)
		mock.ExpectQuery(selectUserTechnologys).WithArgs(uint(9)).
			WillReturnRows(sqlmock.NewRows([]string{"technology_id", "name", "category", "level"}).AddRow(7, "Go", "language", 1))
		req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/users/me/technologies?user_id=1", nil), 9)
		rec := httptest.NewRecorder()
		testsupport.AssertStatus(t, c.GetMine, testsupport.NewCtx(req, rec), http.StatusOK)
		assert.NoError(t, mock.ExpectationsWereMet())
		assert.JSONEq(t, `{"items":[{"technology_id":7,"name":"Go","category":"language","level":1}]}`, rec.Body.String())
	})
}

// 検索語は前後の空白を除いて LIKE に渡し、limit を指定しなければ既定の件数で引く。
func TestTechnologyListPassesQueryAndDefaultLimit(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectQuery(selectTechnologies).WithArgs("%go%", "%go%", "go", "go%", technology.DefaultSearchLimit).WillReturnRows(techRows())
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/technologies?q=%20go%20", nil), 1)
	testsupport.AssertStatus(t, c.List, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// 422 は画面にそのまま出す文言なので、本文の error に入れる。
func TestPutMyTechnologies422Body(t *testing.T) {
	c, mock := newTechnologyController(t)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(putTechRequest(`[{"technology_id":7,"level":4}]`, 9), rec)
	// 本番と同じエラーハンドラで本文を作る（テスト用の echo は既定のハンドラ）。
	middleware.CustomHTTPErrorHandler(c.PutMine(ctx), ctx)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "レベルは1〜3で指定してください", body["error"])
}

// DB の失敗は 422 ではなく 500 にし、生のエラーを本文に出さない（画面は 422 の文言をそのまま出すため）。
func TestPutMyTechnologiesDBErrorIs500(t *testing.T) {
	c, mock := newTechnologyController(t)
	mock.ExpectQuery(countTechnologies).WillReturnError(errors.New("secret db detail"))
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(putTechRequest(`[{"technology_id":7,"level":1}]`, 9), rec)
	middleware.CustomHTTPErrorHandler(c.PutMine(ctx), ctx)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "secret db detail")
	assert.NoError(t, mock.ExpectationsWereMet())
}
