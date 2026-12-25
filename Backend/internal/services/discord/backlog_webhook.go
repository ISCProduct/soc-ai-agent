package discord

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// BacklogWebhookRelay は Backlog の Webhook を受け、Discord の Webhook の形式に組み直して転送する。
//
// Backlog の Webhook は Backlog 独自の JSON（content が課題のオブジェクト）をそのまま送るため、
// Discord の Webhook へ直接向けると 400 で拒否される（content は文字列でなければならない）。
// Backlog は任意のヘッダを付けられないので、受け口の URL のクエリ（backlog_token）で照合する。
type BacklogWebhookRelay struct {
	token      string
	webhookURL string
	issueBase  string // 課題リンクの基点（https://iwasaki-ac.backlog.com）
	http       *http.Client
}

// NewBacklogWebhookRelayFromEnv は設定が揃っていなければ nil を返す（機能を無効にする）。
func NewBacklogWebhookRelayFromEnv() *BacklogWebhookRelay {
	token := strings.TrimSpace(os.Getenv("BACKLOG_WEBHOOK_TOKEN"))
	hook := strings.TrimSpace(os.Getenv("DISCORD_BACKLOG_WEBHOOK_URL"))
	if token == "" || hook == "" {
		return nil
	}
	if len(token) < 24 {
		log.Printf("[BacklogWebhook] BACKLOG_WEBHOOK_TOKEN が短すぎます（24文字以上）。無効にします")
		return nil
	}
	if !webhookPattern.MatchString(hook) {
		// 値そのもの(トークン入り)はログに出さない。
		log.Printf("[BacklogWebhook] DISCORD_BACKLOG_WEBHOOK_URL が Discord の Webhook URL の形式ではありません")
		return nil
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("BACKLOG_BASE_URL")), "/")
	if base == "" {
		base = defaultBacklogBaseURL
	}
	return &BacklogWebhookRelay{
		token:      token,
		webhookURL: hook,
		issueBase:  base,
		http: &http.Client{
			Timeout: 5 * time.Second,
			// リダイレクト先へ Webhook のトークンごと送らない。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Handle は Backlog の Webhook を1件処理し、ALB へ返すステータスを返す。
func (r *BacklogWebhookRelay) Handle(ctx context.Context, token string, body []byte) int {
	if r == nil {
		return http.StatusNotFound
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(r.token)) != 1 {
		return http.StatusUnauthorized
	}
	var ev backlogWebhookEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		return http.StatusBadRequest
	}
	msg := FormatBacklogWebhook(ev, r.issueBase)
	if msg == "" {
		// 通知しない種類のイベント。Backlog に再送させないよう成功で返す。
		return http.StatusNoContent
	}
	if err := r.post(ctx, msg); err != nil {
		log.Printf("[BacklogWebhook] %v", err)
		return http.StatusBadGateway
	}
	return http.StatusNoContent
}

// backlogWebhookEvent は Backlog の Webhook のうち、通知文に使う部分。
type backlogWebhookEvent struct {
	Type    int `json:"type"`
	Project struct {
		ProjectKey string `json:"projectKey"`
		Name       string `json:"name"`
	} `json:"project"`
	Content struct {
		KeyID   int    `json:"key_id"`
		Summary string `json:"summary"`
		Name    string `json:"name"` // Wiki のページ名
		Comment *struct {
			Content string `json:"content"`
		} `json:"comment"`
		Changes []struct {
			Field    string `json:"field"`
			NewValue string `json:"new_value"`
			OldValue string `json:"old_value"`
		} `json:"changes"`
	} `json:"content"`
	CreatedUser struct {
		Name string `json:"name"`
	} `json:"createdUser"`
}

// backlogEventLabels は通知するイベントの種類（Backlog の最近の更新の type）。
var backlogEventLabels = map[int]string{
	1:  "課題を追加",
	2:  "課題を更新",
	3:  "コメント",
	4:  "課題を削除",
	5:  "Wikiを追加",
	6:  "Wikiを更新",
	7:  "Wikiを削除",
	14: "課題をまとめて更新",
}

// backlogFieldLabels は変更項目の表示名。載っていない項目は Backlog の項目名のまま出す。
var backlogFieldLabels = map[string]string{
	"status":     "状態",
	"assigner":   "担当者",
	"limitDate":  "期限日",
	"startDate":  "開始日",
	"priority":   "優先度",
	"summary":    "件名",
	"milestone":  "マイルストーン",
	"resolution": "完了理由",
}

// backlogValueNames は、Backlog の Webhook が ID で送ってくる項目の ID → 表示名（SOCAIAGENT-846）。
// 載っていない ID・名前で届いた値はそのまま出す。
// ponytail: 状態は SOCAIAGENT プロジェクトの値を固定で持つ。状態を増やしたらここにも足す（API で引くなら Lambda に Backlog の API キーが要る）
var backlogValueNames = map[string]map[string]string{
	"status": {
		"1": "未対応", "2": "処理中", "416375": "PR確認待ち", "416451": "保留",
		"3": "処理済み", "437943": "ステージング環境反映", "437944": "リリース待ち", "4": "完了",
	},
	"priority":   {"2": "高", "3": "中", "4": "低"},
	"resolution": {"0": "対応済み", "1": "対応しない", "2": "無効", "3": "重複", "4": "再現しない"},
}

func changeValueName(field, value string) string {
	if name, ok := backlogValueNames[field][strings.TrimSpace(value)]; ok {
		return name
	}
	return value
}

// maxCommentRunes はコメント本文を通知に載せる最大文字数。
const maxCommentRunes = 300

// FormatBacklogWebhook は Discord へ投稿する本文を作る。通知しない種類なら空文字を返す。
func FormatBacklogWebhook(ev backlogWebhookEvent, issueBase string) string {
	label, ok := backlogEventLabels[ev.Type]
	if !ok {
		return ""
	}
	var b strings.Builder
	who := escapeMarkdown(oneLine(ev.CreatedUser.Name))
	if strings.TrimSpace(who) == "" {
		who = "誰か"
	}
	if ev.Content.KeyID > 0 && ev.Project.ProjectKey != "" {
		key := fmt.Sprintf("%s-%d", ev.Project.ProjectKey, ev.Content.KeyID)
		fmt.Fprintf(&b, "**%s** が%s: [%s](%s/view/%s) %s", who, label, key, issueBase, key, escapeMarkdown(oneLine(ev.Content.Summary)))
	} else {
		fmt.Fprintf(&b, "**%s** が%s: %s", who, label, escapeMarkdown(oneLine(firstNonEmpty(ev.Content.Summary, ev.Content.Name))))
	}
	for _, c := range ev.Content.Changes {
		name := backlogFieldLabels[c.Field]
		if name == "" {
			name = escapeMarkdown(oneLine(c.Field))
		}
		fmt.Fprintf(&b, "\n・%s: %s → %s", name, escapeMarkdown(orDash(changeValueName(c.Field, c.OldValue))), escapeMarkdown(orDash(changeValueName(c.Field, c.NewValue))))
	}
	if ev.Content.Comment != nil {
		if text := strings.TrimSpace(ev.Content.Comment.Content); text != "" {
			fmt.Fprintf(&b, "\n> %s", strings.ReplaceAll(escapeMarkdown(truncate(text, maxCommentRunes)), "\n", "\n> "))
		}
	}
	// Discord の content は2000文字まで。
	return truncate(b.String(), 1900)
}

// markdownEscaper は Backlog 由来の文字列を Discord の Markdown として解釈させない。
// 件名などに "[偽](https://...)" を入れてリンクや強調を偽装されないようにする。
var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`,
	"[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`, ">", `\>`, "#", `\#`,
)

func escapeMarkdown(s string) string {
	return markdownEscaper.Replace(s)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（なし）"
	}
	return oneLine(s)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func (r *BacklogWebhookRelay) post(ctx context.Context, content string) error {
	return postDiscordWebhook(ctx, r.http, r.webhookURL, map[string]any{
		"username": "Backlog",
		"content":  content,
		// 課題名やコメントに @everyone などが含まれていても誰にも通知しない。
		"allowed_mentions": map[string]any{"parse": []string{}},
	})
}

// postDiscordWebhook は Discord の Webhook へ JSON を投稿する（Backlog 中継・アラーム中継で共用）。
func postDiscordWebhook(ctx context.Context, client *http.Client, webhookURL string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("discord 投稿のリクエスト作成に失敗しました")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// url.Error には Webhook URL（トークン入り）が含まれるので理由だけ残す。
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("discord への投稿に失敗しました: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("discord への投稿が %d を返しました", resp.StatusCode)
	}
	return nil
}
