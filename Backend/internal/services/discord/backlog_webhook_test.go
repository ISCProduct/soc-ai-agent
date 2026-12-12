package discord

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Backlog の Webhook の送信履歴に出る形（課題の状態変更）。
const backlogStatusChanged = `{"id":1,"project":{"projectKey":"SOCAIAGENT","name":"就活AIエージェント"},"type":2,
"content":{"key_id":741,"summary":"AI面接官の3Dモデル","changes":[{"field":"status","new_value":"処理中","old_value":"未対応"}],
"comment":{"content":"着手します @everyone"}},"createdUser":{"name":"大橋和幸"}}`

func TestFormatBacklogWebhook(t *testing.T) {
	var ev backlogWebhookEvent
	if err := json.Unmarshal([]byte(backlogStatusChanged), &ev); err != nil {
		t.Fatal(err)
	}
	got := FormatBacklogWebhook(ev, "https://iwasaki-ac.backlog.com")
	for _, want := range []string{
		"**大橋和幸** が課題を更新",
		"[SOCAIAGENT-741](https://iwasaki-ac.backlog.com/view/SOCAIAGENT-741)",
		"・状態: 未対応 → 処理中",
		"> 着手します",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q が含まれない:\n%s", want, got)
		}
	}
	// 通知しない種類（例: ファイルの追加）は投稿しない
	if FormatBacklogWebhook(backlogWebhookEvent{Type: 8}, "") != "" {
		t.Error("通知しない種類なのに本文を作った")
	}
}

func TestBacklogWebhookRelay_Handle(t *testing.T) {
	var posted map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &posted)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	relay := &BacklogWebhookRelay{token: "t0ken-0123456789abcdefghij", webhookURL: srv.URL, issueBase: "https://example.backlog.com", http: srv.Client()}

	if got := relay.Handle(context.Background(), "wrong", []byte(backlogStatusChanged)); got != http.StatusUnauthorized {
		t.Fatalf("トークン違いは 401: %d", got)
	}
	if posted != nil {
		t.Fatal("照合に失敗したのに投稿した")
	}
	if got := relay.Handle(context.Background(), relay.token, []byte(backlogStatusChanged)); got != http.StatusNoContent {
		t.Fatalf("転送できたら 204: %d", got)
	}
	content, _ := posted["content"].(string)
	if !strings.Contains(content, "SOCAIAGENT-741") {
		t.Fatalf("Discord の content に課題が無い: %v", posted)
	}
	// 課題名やコメントの @everyone で誰かに通知が飛ばないよう、メンションは全て無効にする
	am, _ := posted["allowed_mentions"].(map[string]any)
	if parse, _ := am["parse"].([]any); am == nil || len(parse) != 0 {
		t.Fatalf("メンションを無効にしていない: %v", posted["allowed_mentions"])
	}
	if got := relay.Handle(context.Background(), relay.token, []byte("not json")); got != http.StatusBadRequest {
		t.Fatalf("壊れた本文は 400: %d", got)
	}
	var disabled *BacklogWebhookRelay
	if got := disabled.Handle(context.Background(), "x", nil); got != http.StatusNotFound {
		t.Fatalf("未設定なら 404: %d", got)
	}
}

func TestNewBacklogWebhookRelayFromEnv(t *testing.T) {
	t.Setenv("BACKLOG_WEBHOOK_TOKEN", "short")
	t.Setenv("DISCORD_BACKLOG_WEBHOOK_URL", "https://discord.com/api/webhooks/1/abc")
	if NewBacklogWebhookRelayFromEnv() != nil {
		t.Error("短いトークンでは有効にしない")
	}
	t.Setenv("BACKLOG_WEBHOOK_TOKEN", strings.Repeat("a", 32))
	t.Setenv("DISCORD_BACKLOG_WEBHOOK_URL", "https://example.com/hook")
	if NewBacklogWebhookRelayFromEnv() != nil {
		t.Error("Discord 以外の URL へは転送しない")
	}
	t.Setenv("DISCORD_BACKLOG_WEBHOOK_URL", "https://discord.com/api/webhooks/1/abc")
	if NewBacklogWebhookRelayFromEnv() == nil {
		t.Error("設定が揃えば有効にする")
	}
}

func TestFormatBacklogWebhook_EscapesMarkdown(t *testing.T) {
	// 件名に Markdown を入れてリンクや強調を偽装されない
	ev := backlogWebhookEvent{Type: 1}
	ev.Project.ProjectKey = "SOCAIAGENT"
	ev.Content.KeyID = 1
	ev.Content.Summary = "[公式](https://evil.example) **重要**"
	ev.CreatedUser.Name = "攻撃者"
	got := FormatBacklogWebhook(ev, "https://iwasaki-ac.backlog.com")
	if strings.Contains(got, "[公式](https://evil.example)") || strings.Contains(got, "**重要**") {
		t.Fatalf("Markdown がそのまま残っている: %s", got)
	}
	if !strings.Contains(got, "[SOCAIAGENT-1](https://iwasaki-ac.backlog.com/view/SOCAIAGENT-1)") {
		t.Fatalf("課題リンクは残すべき: %s", got)
	}
}

// Backlog の Webhook は状態・優先度・完了理由を ID で送る。数値のまま出さず名前にする（SOCAIAGENT-846）
func TestFormatBacklogWebhook_ChangeValueNames(t *testing.T) {
	tests := []struct {
		name  string
		field string
		old   string
		new   string
		want  string
	}{
		{"状態の ID は名前にする", "status", "1", "2", "・状態: 未対応 → 処理中"},
		{"独自の状態も名前にする", "status", "416375", "437943", "・状態: PR確認待ち → ステージング環境反映"},
		{"優先度の ID は名前にする", "priority", "3", "2", "・優先度: 中 → 高"},
		{"完了理由の 0 も名前にする", "resolution", "", "0", "・完了理由: （なし） → 対応済み"},
		{"知らない ID は数値のまま出す", "status", "4", "999999", "・状態: 完了 → 999999"},
		{"名前で届いたらそのまま出す", "status", "未対応", "処理中", "・状態: 未対応 → 処理中"},
		{"ID を使わない項目は変えない", "summary", "1", "2", "・件名: 1 → 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ev backlogWebhookEvent
			ev.Type = 2
			ev.Project.ProjectKey = "SOCAIAGENT"
			ev.Content.KeyID = 1
			ev.Content.Changes = append(ev.Content.Changes, struct {
				Field    string `json:"field"`
				NewValue string `json:"new_value"`
				OldValue string `json:"old_value"`
			}{Field: tt.field, NewValue: tt.new, OldValue: tt.old})
			got := FormatBacklogWebhook(ev, "https://example.backlog.com")
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want to contain %q", got, tt.want)
			}
		})
	}
}
