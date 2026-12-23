package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/middleware"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// setupEcho はテスト用のEchoインスタンスを生成する
func setupEcho() *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	return e
}

func decodeErrResp(t *testing.T, rec *httptest.ResponseRecorder) middleware.ErrorResponse {
	t.Helper()
	var resp middleware.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("レスポンスのJSONデコード失敗: %v (body=%s)", err, rec.Body.String())
	}
	return resp
}

// ── NewAPIError ────────────────────────────────────────────────────────────────

func TestNewAPIError_WithCode(t *testing.T) {
	e := setupEcho()
	e.GET("/", func(c echo.Context) error {
		return NewAPIError(http.StatusConflict, ErrCodeDuplicateEmail, "email already exists")
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
	resp := decodeErrResp(t, rec)
	if resp.Code != ErrCodeDuplicateEmail {
		t.Errorf("code = %q, want %q", resp.Code, ErrCodeDuplicateEmail)
	}
	if resp.Error != "email already exists" {
		t.Errorf("error = %q, want %q", resp.Error, "email already exists")
	}
}

func TestNewAPIError_WithDetail(t *testing.T) {
	e := setupEcho()
	e.GET("/", func(c echo.Context) error {
		return NewAPIError(http.StatusBadRequest, ErrCodeValidationError, "invalid input", "nameフィールドは必須です")
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	resp := decodeErrResp(t, rec)
	if resp.Detail != "nameフィールドは必須です" {
		t.Errorf("detail = %q, want %q", resp.Detail, "nameフィールドは必須です")
	}
}

func TestNewAPIError_WithoutDetail(t *testing.T) {
	e := setupEcho()
	e.GET("/", func(c echo.Context) error {
		return NewAPIError(http.StatusNotFound, ErrCodeNotFound, "not found")
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("JSONデコード失敗: %v", err)
	}
	if _, exists := raw["detail"]; exists {
		t.Error("detail を省略したとき JSON に含まれるべきでない")
	}
}

// ── InternalError ─────────────────────────────────────────────────────────

func TestEchoInternalError(t *testing.T) {
	e := setupEcho()
	e.GET("/", func(c echo.Context) error {
		return InternalError(errors.New("db connection failed"))
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	resp := decodeErrResp(t, rec)
	if resp.Code != ErrCodeInternalError {
		t.Errorf("code = %q, want %q", resp.Code, ErrCodeInternalError)
	}
	if resp.Error != InternalServerErrorMessage {
		t.Errorf("error = %q, want %q", resp.Error, InternalServerErrorMessage)
	}
}

// ── UintParam ─────────────────────────────────────────────────────────────

func TestEchoUintParam_Valid(t *testing.T) {
	e := setupEcho()
	e.GET("/items/:id", func(c echo.Context) error {
		id, err := UintParam(c, "id")
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]uint{"id": id})
	})

	req := httptest.NewRequest(http.MethodGet, "/items/42", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestEchoUintParam_Invalid(t *testing.T) {
	tests := []struct {
		name  string
		param string
	}{
		{"文字列", "abc"},
		{"ゼロ", "0"},
		{"負の値", "-1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := setupEcho()
			e.GET("/items/:id", func(c echo.Context) error {
				_, err := UintParam(c, "id")
				return err
			})

			req := httptest.NewRequest(http.MethodGet, "/items/"+tt.param, nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("param=%q: status = %d, want %d", tt.param, rec.Code, http.StatusBadRequest)
			}
			resp := decodeErrResp(t, rec)
			if resp.Code != ErrCodeValidationError {
				t.Errorf("param=%q: code = %q, want %q", tt.param, resp.Code, ErrCodeValidationError)
			}
		})
	}
}

// ── LimitQuery ────────────────────────────────────────────────────────────

// TestLimitQuery は一覧APIの limit が既定値と上限100の間に収まることを固定する(#1478)。
//
// 上限が無いと limit=1000000 がそのままサービス/DBへ渡り、1リクエストで
// 全件が読まれてJSON化される。
func TestLimitQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
		def   int
		want  int
	}{
		{name: "未指定は既定値", query: "", def: 20, want: 20},
		{name: "上限内はそのまま", query: "?limit=30", def: 20, want: 30},
		{name: "上限ちょうど", query: "?limit=100", def: 20, want: 100},
		{name: "上限超過は100へ頭打ち", query: "?limit=101", def: 20, want: MaxListLimit},
		{name: "極端な値も100へ頭打ち", query: "?limit=1000000", def: 20, want: MaxListLimit},
		{name: "0は既定値", query: "?limit=0", def: 10, want: 10},
		{name: "負値は既定値", query: "?limit=-1", def: 10, want: 10},
		{name: "数値以外は既定値", query: "?limit=abc", def: 10, want: 10},
		{name: "既定値が上限を超えていても100へ頭打ち", query: "", def: 500, want: MaxListLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+tt.query, nil)
			rec := httptest.NewRecorder()
			c := setupEcho().NewContext(req, rec)
			if got := LimitQuery(c, "limit", tt.def); got != tt.want {
				t.Fatalf("LimitQuery() = %d, want %d", got, tt.want)
			}
		})
	}
}

// ── エラーコード定数 ──────────────────────────────────────────────────────────

func TestErrorCodeConstants(t *testing.T) {
	codes := []string{
		ErrCodeDuplicateEmail,
		ErrCodeNotFound,
		ErrCodeValidationError,
		ErrCodeUnauthorized,
		ErrCodeForbidden,
		ErrCodeInvalidStatus,
		ErrCodeInternalError,
		ErrCodeServiceUnavail,
		ErrCodeConflict,
		ErrCodeTooManyRequests,
	}
	seen := make(map[string]bool)
	for _, c := range codes {
		if c == "" {
			t.Error("空のエラーコード定数が存在する")
		}
		if seen[c] {
			t.Errorf("重複したエラーコード定数: %q", c)
		}
		seen[c] = true
	}
}

// TestPageQuery は一覧APIの page の読み取りと上限を固定する（SOCAIAGENT-782）。
// 上限を超えた page は 400 にする。(page-1)*limit が溢れて負の offset になり、先頭ページが返るのを防ぐ。
func TestPageQuery(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		def     int
		want    int
		wantErr bool
	}{
		{name: "未指定は既定値", query: "", def: 1, want: 1},
		{name: "数字でないは既定値", query: "?page=abc", def: 1, want: 1},
		{name: "0は既定値", query: "?page=0", def: 1, want: 1},
		{name: "負は既定値", query: "?page=-3", def: 1, want: 1},
		{name: "読めないほど大きい値は既定値（今までと同じ）", query: "?page=99999999999999999999", def: 1, want: 1},
		{name: "通常", query: "?page=5", def: 1, want: 5},
		{name: "上限ちょうど", query: "?page=10000", def: 1, want: MaxListPage},
		{name: "上限+1は400", query: "?page=10001", def: 1, wantErr: true},
		{name: "int64の最大は400", query: "?page=9223372036854775807", def: 1, wantErr: true},
		{name: "既定値が2", query: "", def: 2, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+tt.query, nil)
			rec := httptest.NewRecorder()
			c := setupEcho().NewContext(req, rec)
			got, err := PageQuery(c, "page", tt.def)
			if tt.wantErr {
				var he *echo.HTTPError
				if !errors.As(err, &he) || he.Code != http.StatusBadRequest {
					t.Fatalf("400 の echo.HTTPError を期待したが %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("エラーなしを期待したが %v", err)
			}
			if got != tt.want {
				t.Fatalf("PageQuery() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestNotFoundOrInternal は「対象が無い」だけを 404 にし、それ以外は DB の文言を出さずに 500 にすることを見る（SOCAIAGENT-776）。
func TestNotFoundOrInternal(t *testing.T) {
	t.Run("見つからないは404", func(t *testing.T) {
		var he *echo.HTTPError
		if err := NotFoundOrInternal(fmt.Errorf("wrap: %w", gorm.ErrRecordNotFound), "company not found"); !errors.As(err, &he) || he.Code != http.StatusNotFound || he.Message != "company not found" {
			t.Fatalf("404 company not found を期待したが %v", err)
		}
	})
	t.Run("それ以外は500で、本文に元の文言を出さない", func(t *testing.T) {
		var he *echo.HTTPError
		err := NotFoundOrInternal(errors.New("dial tcp 10.0.0.1: connection refused"), "company not found")
		if !errors.As(err, &he) || he.Code != http.StatusInternalServerError {
			t.Fatalf("500 を期待したが %v", err)
		}
		apiErr, ok := he.Message.(middleware.APIError)
		if !ok || apiErr.Code != ErrCodeInternalError {
			t.Fatalf("INTERNAL_ERROR を期待したが %#v", he.Message)
		}
		if strings.Contains(fmt.Sprint(he.Message), "dial tcp") {
			t.Fatalf("本文に DB の文言が出ている: %v", he.Message)
		}
	})
}

func TestNameQuery(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		want    string
		wantErr bool
	}{
		{name: "未指定は空", query: "", want: ""},
		{name: "前後の空白は除く", query: "q=+%E3%83%86%E3%82%B9%E3%83%88+", want: "テスト"},
		{name: "空白のみは空", query: "q=+%E3%80%80", want: ""},
		{name: "上限ちょうどは通す", query: "q=" + strings.Repeat("a", MaxNameQueryRunes), want: strings.Repeat("a", MaxNameQueryRunes)},
		{name: "上限を超えると400", query: "q=" + strings.Repeat("a", MaxNameQueryRunes+1), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			c := e.NewContext(httptest.NewRequest(http.MethodGet, "/?"+tt.query, nil), httptest.NewRecorder())
			got, err := NameQuery(c, "q")
			if tt.wantErr {
				var he *echo.HTTPError
				if !errors.As(err, &he) || he.Code != http.StatusBadRequest {
					t.Fatalf("400 を期待: err=%v", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("NameQuery = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}
