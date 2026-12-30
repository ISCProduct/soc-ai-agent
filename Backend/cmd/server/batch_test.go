package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// 日次バッチは成功したときだけ成功ログを1行出す。失敗・panic のときは出さない（SOCAIAGENT-1068）。
// 成功ログはメトリクスフィルタが拾うので、msg と name の形が変わらないことも確かめる。
func TestDailyBatchLogsOnlyOnSuccess(t *testing.T) {
	tests := []struct {
		name   string
		fn     func() error
		wantOK bool
	}{
		{name: "成功", fn: func() error { return nil }, wantOK: true},
		{name: "失敗", fn: func() error { return errors.New("db down") }, wantOK: false},
		{name: "別タスクが実行中", fn: func() error { return errBatchSkipped }, wantOK: false},
		{name: "panic", fn: func() error { panic("boom") }, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })

			func() {
				// 本番では safego.Every が recover する
				defer func() { _ = recover() }()
				dailyBatch("expired_tokens", tt.fn)()
			}()

			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if !tt.wantOK {
				if buf.Len() != 0 {
					t.Fatalf("成功ログが出てはいけない: %q", buf.String())
				}
				return
			}
			if len(lines) != 1 {
				t.Fatalf("成功ログは1行のはず: %q", buf.String())
			}
			var rec map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
				t.Fatal(err)
			}
			if rec["msg"] != "[batch] ok" || rec["name"] != "expired_tokens" {
				t.Fatalf("msg/name が違う: %v", rec)
			}
		})
	}
}
