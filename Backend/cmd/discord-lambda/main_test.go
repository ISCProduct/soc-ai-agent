package main

// Lambda の入口のルーティングテスト（#1388）。
// 実行: cd Backend && go test ./cmd/discord-lambda/ -v
//
// 同じ Lambda が ALB（Discord Interaction）と EventBridge Scheduler の
// 両方から呼ばれる。取り違えると、スケジューラの起動要求が署名検証で弾かれて
// 稼働日に本番が上がらない、あるいは Discord のリクエストで
// ワークフローが暴発する。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"Backend/internal/services/discord"
)

func TestSchedulerEvent_Discordのペイロードと区別できる(t *testing.T) {
	// Discord の Interaction には source フィールドが無い。
	// ALB 経由のリクエスト本体（base64 or 生JSON）が source を持たないことを確認する。
	albPayload := `{"httpMethod":"POST","headers":{"x-signature-ed25519":"abc"},"body":"{\"type\":1}","isBase64Encoded":false}`

	var ev schedulerEvent
	if err := json.Unmarshal([]byte(albPayload), &ev); err != nil {
		t.Fatalf("パースに失敗: %v", err)
	}
	if ev.Source == schedulerSource {
		t.Error("ALB のリクエストがスケジューラ起動と誤判定される")
	}
}

func TestSchedulerEvent_スケジューラのペイロードを認識する(t *testing.T) {
	payload := `{"source":"prod-uptime-scheduler","workflow":"prod-uptime-scheduler.yml"}`

	var ev schedulerEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		t.Fatalf("パースに失敗: %v", err)
	}
	if ev.Source != schedulerSource {
		t.Errorf("source を認識できない: %q", ev.Source)
	}
	if ev.Workflow != "prod-uptime-scheduler.yml" {
		t.Errorf("workflow を認識できない: %q", ev.Workflow)
	}
}

// ディスパッチャ未設定は成功にしない。
//
// 成功扱いにすると「起動しなかったのに誰も気づかない」状態に戻る。
// それがこのIssueで直している問題そのもの。
func TestHandleScheduled_未設定ならエラーにする(t *testing.T) {
	// token/repo 未設定の dispatcher は Enabled() が false になり、
	// DispatchWorkflow は (false, nil) を返す。
	t.Setenv("GITHUB_DISPATCH_TOKEN", "")
	t.Setenv("GITHUB_DISPATCH_REPO", "")

	_, err := handleScheduled(context.Background(), discord.NewWorkflowDispatcherFromEnv(), schedulerEvent{
		Source:   schedulerSource,
		Workflow: "prod-uptime-scheduler.yml",
	})
	if err == nil {
		t.Error("未設定を成功扱いにしてはいけない（起動しなくても気づけなくなる）")
	}
}

func TestBacklogWebhook_クエリで振り分け未設定なら404(t *testing.T) {
	// Backlog の Webhook は同じパスに backlog_token を付けて届く。中継が未設定なら 404 で、Discord の処理へは流さない
	handler := newLambdaHandler(nil, nil, nil, nil, nil)
	raw := json.RawMessage(`{"httpMethod":"POST","path":"/api/discord/interactions","queryStringParameters":{"backlog_token":"x"},"body":"{}","isBase64Encoded":false}`)
	resp, err := handler(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(resp)
	if !strings.Contains(string(b), `"statusCode":404`) {
		t.Fatalf("404 のはず: %s", b)
	}
}

func TestDecodeSNSEvent(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "SNSイベント", raw: `{"Records":[{"EventSource":"aws:sns","Sns":{"TopicArn":"arn:aws:sns:ap-northeast-1:123456789012:soc-stg-alarms","Message":"{}"}}]}`, want: true},
		{name: "SNS以外のRecords", raw: `{"Records":[{"eventSource":"aws:sqs"}]}`},
		{name: "ALBリクエスト", raw: `{"httpMethod":"POST","path":"/api/discord/interactions","body":"{}"}`},
		{name: "スケジューラ", raw: `{"source":"prod-uptime-scheduler","workflow":"prod-uptime-scheduler.yml"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, got := decodeSNSEvent(json.RawMessage(tt.raw)); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewLambdaHandler_SNSは中継が未設定ならerror(t *testing.T) {
	// ALB として 400 を返して成功扱いにすると、アラームが黙って消える
	raw := json.RawMessage(`{"Records":[{"EventSource":"aws:sns","Sns":{"TopicArn":"arn:aws:sns:ap-northeast-1:123456789012:soc-stg-alarms","Message":"{}"}}]}`)
	if _, err := newLambdaHandler(nil, nil, nil, nil, nil)(context.Background(), raw); err == nil {
		t.Fatal("未設定を成功扱いにしてはいけない")
	}
}
