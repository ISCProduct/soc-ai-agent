package openai

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"

	"Backend/internal/usagectx"
)

// TestUnknownFeatureLogsCaller は機能名の無い記録だけ呼び出し元を1行ログに出すことを検証する（SOCAIAGENT-1082）。
// 入力本文は記録層に渡らないので出ようがないが、モデル名と file:line 以外を出さないことも見る。
func TestUnknownFeatureLogsCaller(t *testing.T) {
	tests := []struct {
		name    string
		ctx     context.Context
		report  func(cli *Client, ctx context.Context)
		wantLog bool
	}{
		{
			name:    "機能名なしの生成は呼び出し元を出す",
			ctx:     context.Background(),
			report:  func(cli *Client, ctx context.Context) { cli.reportUsage(ctx, usageReport{model: "gpt-4o-mini"}) },
			wantLog: true,
		},
		{
			name:    "機能名ありは出さない",
			ctx:     usagectx.WithFeature(context.Background(), usagectx.FeatureESReview),
			report:  func(cli *Client, ctx context.Context) { cli.reportUsage(ctx, usageReport{model: "gpt-4o-mini"}) },
			wantLog: false,
		},
		{
			name:    "機能名なしのRAG経由も出す",
			ctx:     context.Background(),
			report:  func(cli *Client, ctx context.Context) { cli.ReportProxyUsage(ctx, ProxyUsage{Model: "gpt-4o-mini"}) },
			wantLog: true,
		},
		{
			name:    "機能名なしの音声も出す",
			ctx:     context.Background(),
			report:  func(cli *Client, ctx context.Context) { cli.ReportAudioUsage(ctx, AudioUsage{Model: "gpt-4o-mini"}) },
			wantLog: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(prev) })

			cli := &Client{OnUsage: func(Usage) {}}
			tt.report(cli, tt.ctx)

			out := buf.String()
			if !tt.wantLog {
				if strings.Contains(out, "[ai-usage]") {
					t.Fatalf("機能名ありなのにログが出た: %q", out)
				}
				return
			}
			if strings.Count(out, "[ai-usage] feature=unknown") != 1 {
				t.Fatalf("unknown ログが1行でない: %q", out)
			}
			// 記録層（internal/openai の本体）ではなく、このテストファイルを呼び出し元として指す
			if !strings.Contains(out, "caller=") || !strings.Contains(out, "unknown_caller_log_test.go:") {
				t.Fatalf("呼び出し元がテストファイルを指していない: %q", out)
			}
			if !strings.Contains(out, "model=gpt-4o-mini") {
				t.Fatalf("モデル名が無い: %q", out)
			}
		})
	}
}
