// Command discord-lambda は Discord Interactions Endpoint を提供する Lambda。
//
// 受け口を backend（staging上）からここへ移した。staging はデプロイ後1時間で
// 自動停止するため、本番を起動する /prod の受け口がその間使えず、
// 「アプリケーションは時間内に応答しませんでした」になっていた。
// 本番の起動/停止を指示する口が、止まる環境に乗っていてはいけない。
//
// 公開は既存の staging ALB のリスナールール経由で行う。ALB は EC2 とは独立して
// 常時稼働しているので、staging が停止していてもこの受け口は生きている。
// 既に払っている ALB を使うため追加コストが無く、URL も
// https://api-stg.shukatsu-ai.jp/api/discord/interactions のまま変わらない。
//
// Lambda Function URL は設定が正当でも 403 (AccessDeniedException) から
// 抜けられなかった（AuthType=NONE・リソースポリシー正当・DNS/TLS正常・
// 関数本体は invoke で動作確認済み、URL再作成でも解消せず）。
// アカウント側の制限が疑われるが特定できないため ALB 経由にしている。
//
// SSM も GitHub API もパブリックエンドポイントなので VPC には入れない
// （NAT Gateway が不要になる）。
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"Backend/internal/services/discord"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
)

func main() {
	ctx := context.Background()

	uptime, err := discord.NewUptimeServiceFromEnv(ctx)
	if err != nil {
		// 起動時に落としてよい。SSMを読めない状態で受け付けても
		// 「失敗しました」を返すだけで、原因がDiscord側からは分からない。
		log.Fatalf("UptimeService の初期化に失敗しました: %v", err)
	}
	staging, err := discord.NewStagingUptimeServiceFromEnv(ctx)
	if err != nil {
		log.Fatalf("StagingUptimeService の初期化に失敗しました: %v", err)
	}

	handler := discord.NewHandler(
		uptime,
		staging,
		discord.NewWorkflowDispatcherFromEnv(),
		os.Getenv("DISCORD_PUBLIC_KEY"),
		os.Getenv("DISCORD_ALLOWED_ROLE_ID"),
	)

	// /link 系と期限リマインド。Bot キーが無ければ付けない(コマンドは「利用できません」を返す)。
	// 他のコマンドを巻き込んで起動失敗にはしない。
	var reminder *discord.ReminderService
	if backlog := discord.NewBacklogClientFromEnv(); backlog != nil {
		links, err := discord.NewLinkServiceFromEnv(ctx)
		if err != nil {
			log.Fatalf("LinkService の初期化に失敗しました: %v", err)
		}
		handler.WithLinks(links, backlog)
		handler.WithDeadline(backlog, backlog.ProjectKey(), backlog.BaseURL())
		reminder = discord.NewReminderServiceFromEnv(backlog, links)
		if reminder != nil {
			reminder.SetReviews(discord.NewGitHubReviewClientFromEnv())
		}
	}

	// Backlog の Webhook を Discord へ転送する口。設定が無ければ無効（その URL は 404）。
	relay := discord.NewBacklogWebhookRelayFromEnv()

	// CloudWatch アラームの SNS 通知を Discord へ流す口。未設定でも起動はする（SNS が来たらエラーにする）。
	alarm := discord.NewAlarmRelayFromEnv()

	lambda.Start(newLambdaHandler(handler, discord.NewWorkflowDispatcherFromEnv(), reminder, relay, alarm))
}

// schedulerEvent は EventBridge Scheduler から渡す固定ペイロード（#1388）。
//
// GitHub ホストの scheduled workflow はベストエフォートで、実測では
// 毎時のはずの prod-uptime-scheduler が平均4時間・最大5.5時間空いていた。
// 稼働日の朝に本番が起動していない事故につながるため、発火は AWS 側の
// スケジューラに任せ、ここから workflow_dispatch で既存ワークフローを叩く。
//
// 起動手順（RDS待ち、chroma→rag-review→backend→frontend の順序、
// オートスケーリング下限の同期）はワークフローが持っている。Go 側に書き直すと
// 二重管理になり、片方だけ直して本番が中途半端に起動する事故になる。
type schedulerEvent struct {
	Source   string `json:"source"`
	Workflow string `json:"workflow"`
	// DryRun は期限リマインドで、投稿せず本文だけ返す(手動の確認用)。
	DryRun bool `json:"dry_run"`
}

// schedulerSource は EventBridge からの呼び出しであることを示す値。
// Discord の Interaction ペイロードと取り違えないよう、固定文字列で判定する。
const schedulerSource = "prod-uptime-scheduler"

// reminderSource は Backlog の期限リマインドを起動する EventBridge からの目印。
const reminderSource = "backlog-deadline-reminder"

// newLambdaHandler は ALB からの Discord Interaction と、
// EventBridge Scheduler からの起動要求の両方を受ける。
//
// 入口を分けずに1つの Lambda で受けるのは、本番を起動する口を増やさないため。
// ALB 経由の受け口は staging が停止していても生きている（既存の構成）。
func newLambdaHandler(h *discord.Handler, dispatcher *discord.WorkflowDispatcher, reminder *discord.ReminderService, relay *discord.BacklogWebhookRelay, alarm *discord.AlarmRelay) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		// SNS（CloudWatch アラーム）からの呼び出し。ALB として解釈すると 400 を返すだけで通知が消える。
		if ev, ok := decodeSNSEvent(raw); ok {
			if err := alarm.Handle(ctx, ev); err != nil {
				return nil, err
			}
			return map[string]string{"status": "relayed"}, nil
		}

		// EventBridge Scheduler からの呼び出しかを先に判定する。
		// ALB のリクエストには source フィールドが無いので取り違えない。
		var ev schedulerEvent
		if err := json.Unmarshal(raw, &ev); err == nil {
			switch ev.Source {
			case schedulerSource:
				return handleScheduled(ctx, dispatcher, ev)
			case reminderSource:
				return handleReminder(ctx, reminder, ev)
			}
		}

		var req events.ALBTargetGroupRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			log.Printf("[Discord] event decode error: %v", err)
			return textResponse(http.StatusBadRequest), nil
		}
		// Backlog の Webhook は同じパスにクエリ backlog_token を付けて届く（ALB のルールはパスしか見ないので、
		// インフラを増やさずに受けられる）。Discord の Interaction には付かない。
		if token, ok := req.QueryStringParameters[backlogTokenParam]; ok && req.HTTPMethod == http.MethodPost && req.Path == backlogWebhookPath {
			return handleBacklogWebhook(ctx, relay, token, req), nil
		}
		return handleALB(ctx, h, req)
	}
}

// decodeSNSEvent は SNS からの呼び出しなら true を返す（Records[0].EventSource == "aws:sns"）。
func decodeSNSEvent(raw json.RawMessage) (events.SNSEvent, bool) {
	var ev events.SNSEvent
	if err := json.Unmarshal(raw, &ev); err != nil || len(ev.Records) == 0 || ev.Records[0].EventSource != "aws:sns" {
		return events.SNSEvent{}, false
	}
	return ev, true
}

// backlogTokenParam は Backlog の Webhook を見分けて照合するクエリ。
const backlogTokenParam = "backlog_token"

// backlogWebhookPath は Backlog の Webhook を受けるパス（Discord の受け口と同じ。ALB のルールがこのパスだけを流す）。
const backlogWebhookPath = "/api/discord/interactions"

// handleBacklogWebhook は Backlog の Webhook を Discord へ転送する。
func handleBacklogWebhook(ctx context.Context, relay *discord.BacklogWebhookRelay, token string, req events.ALBTargetGroupRequest) events.ALBTargetGroupResponse {
	body, err := decodeBody(req)
	if err != nil {
		return textResponse(http.StatusBadRequest)
	}
	// ALB はクエリをURLエンコードしたまま渡す。
	if unescaped, err := url.QueryUnescape(token); err == nil {
		token = unescaped
	}
	return textResponse(relay.Handle(ctx, token, body))
}

// handleScheduled はワークフローを起動する。
//
// 失敗しても Lambda をエラー終了させる。EventBridge のリトライに任せられるうえ、
// 成功扱いにすると「起動しなかったのに誰も気づかない」状態に戻る。
func handleScheduled(ctx context.Context, dispatcher *discord.WorkflowDispatcher, ev schedulerEvent) (any, error) {
	dispatched, err := dispatcher.DispatchWorkflow(ctx, ev.Workflow)
	if err != nil {
		log.Printf("[Scheduler] workflow dispatch failed: %v", err)
		return nil, err
	}
	if !dispatched {
		// トークン未設定。設定漏れに気づけるようエラーにする。
		log.Printf("[Scheduler] workflow dispatch skipped: dispatcher not configured")
		return nil, errDispatcherNotConfigured
	}
	log.Printf("[Scheduler] workflow dispatched: %s", ev.Workflow)
	return map[string]string{"status": "dispatched", "workflow": ev.Workflow}, nil
}

var errDispatcherNotConfigured = errors.New("workflow dispatcher is not configured")

var errReminderNotConfigured = errors.New("backlog deadline reminder is not configured")

// handleReminder は期限が近い・切れた課題を Discord へ投稿する。
//
// 失敗は Lambda のエラーにして CloudWatch に残す。再試行はしない(スケジュール側で
// 0 回)。投稿が成功したあとの失敗で再実行すると、同じ通知が二重に飛ぶため。
func handleReminder(ctx context.Context, reminder *discord.ReminderService, ev schedulerEvent) (any, error) {
	if reminder == nil {
		log.Printf("[Reminder] skipped: not configured")
		return nil, errReminderNotConfigured
	}
	res, err := reminder.Run(ctx, ev.DryRun)
	if err != nil {
		log.Printf("[Reminder] failed: %v", err)
		return nil, err
	}
	log.Printf("[Reminder] issues=%d messages=%d posted=%v dry_run=%v", res.Issues, len(res.Messages), res.Posted, ev.DryRun)
	return res, nil
}

func handleALB(ctx context.Context, h *discord.Handler, req events.ALBTargetGroupRequest) (events.ALBTargetGroupResponse, error) {
	body, err := decodeBody(req)
	if err != nil {
		log.Printf("[Discord] body decode error: %v", err)
		return textResponse(http.StatusBadRequest), nil
	}

	// ALB はヘッダ名を小文字にして渡す。
	status, resp := h.Handle(ctx, body,
		req.Headers["x-signature-ed25519"],
		req.Headers["x-signature-timestamp"],
	)
	if resp == nil {
		return textResponse(status), nil
	}

	payload, err := json.Marshal(resp)
	if err != nil {
		log.Printf("[Discord] response marshal error: %v", err)
		return textResponse(http.StatusInternalServerError), nil
	}

	return events.ALBTargetGroupResponse{
		StatusCode:        status,
		StatusDescription: statusDescription(status),
		Headers:           map[string]string{"Content-Type": "application/json"},
		Body:              string(payload),
	}, nil
}

// errBodyTooLarge は署名検証前に打ち切った場合のエラー。
var errBodyTooLarge = errors.New("body too large")

func decodeBody(req events.ALBTargetGroupRequest) ([]byte, error) {
	// base64のデコード後は元より小さくなるので、デコード前の長さで判定してよい。
	// 署名検証前に大きなペイロードを展開しないためのガード。
	if len(req.Body) > discord.MaxBodyBytes {
		return nil, errBodyTooLarge
	}
	if !req.IsBase64Encoded {
		return []byte(req.Body), nil
	}
	return base64.StdEncoding.DecodeString(req.Body)
}

// textResponse は本文を持たない応答を作る。
// Discordへ内部情報を返さないよう、ステータスの標準文言だけを返す。
func textResponse(status int) events.ALBTargetGroupResponse {
	return events.ALBTargetGroupResponse{
		StatusCode:        status,
		StatusDescription: statusDescription(status),
		Headers:           map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:              http.StatusText(status),
	}
}

// statusDescription は ALB が要求する "200 OK" 形式の文字列を作る。
func statusDescription(status int) string {
	return strconv.Itoa(status) + " " + http.StatusText(status)
}
