package admin

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// TestParseHiredAt は卒業生就職の就職日の読み取りを見る（SOCAIAGENT-778）。
// 読めない日付は、黙って捨てずに 400 にする。空・空白だけは未設定（nil）。
func TestParseHiredAt(t *testing.T) {
	apr1 := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		raw     string
		want    *time.Time
		wantErr bool
	}{
		{name: "空は未設定", raw: ""},
		{name: "空白だけも未設定", raw: "   "},
		{name: "YYYY-MM-DD", raw: "2026-04-01", want: &apr1},
		{name: "前後の空白は除く", raw: " 2026-04-01 ", want: &apr1},
		{name: "区切りがスラッシュ", raw: "2026/04/01", wantErr: true},
		{name: "存在しない月日", raw: "2026-13-40", wantErr: true},
		{name: "存在しない日（2月30日）", raw: "2026-02-30", wantErr: true},
		{name: "月日が1桁", raw: "2026-4-1", wantErr: true},
		{name: "区切りなし", raw: "20260401", wantErr: true},
		{name: "日時は受け付けない", raw: "2026-04-01T00:00:00Z", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseHiredAt(tt.raw)
			if tt.wantErr {
				var he *echo.HTTPError
				if !errors.As(err, &he) {
					t.Fatalf("echo.HTTPError を期待したが %v", err)
				}
				if he.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400", he.Code)
				}
				if he.Message != hiredAtFormatMessage {
					t.Errorf("message = %v, want %q", he.Message, hiredAtFormatMessage)
				}
				if got != nil {
					t.Errorf("エラーのときは nil を返す。got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("エラーなしを期待したが %v", err)
			}
			if (got == nil) != (tt.want == nil) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			if got != nil && !got.Equal(*tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
