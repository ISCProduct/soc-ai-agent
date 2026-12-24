package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
)

func TestRun(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	tests := []struct {
		name     string
		url      string
		wantCode int
		wantOut  string
	}{
		{"集計できる", "redis://" + mr.Addr() + "/0", 0, `"counts"`},
		// 接続できないときは終了コード 1。パスワード入りの URL は出さない。
		{"接続できない", "redis://app:SYNTHETIC-PASSWORD@127.0.0.1:1/0", 1, ""},
		{"未設定", "", 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(nil, tt.url, &out, &errOut); code != tt.wantCode {
				t.Fatalf("code = %d, want %d (stderr=%q)", code, tt.wantCode, errOut.String())
			}
			if !strings.Contains(out.String(), tt.wantOut) {
				t.Errorf("stdout = %q", out.String())
			}
			if all := out.String() + errOut.String(); strings.Contains(all, "SYNTHETIC-PASSWORD") || strings.Contains(all, "127.0.0.1:1") {
				t.Errorf("接続情報が出力に含まれる: %q", all)
			}
		})
	}
}
