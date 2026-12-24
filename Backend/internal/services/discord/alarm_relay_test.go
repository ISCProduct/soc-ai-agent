package discord

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

// 合成データ。アカウントIDは AWS ドキュメントの例示値。
const (
	prodTopicARN    = "arn:aws:sns:ap-northeast-1:123456789012:soc-app-alarms"
	stagingTopicARN = "arn:aws:sns:ap-northeast-1:123456789012:soc-stg-alarms"
)

func alarmJSON(name, state, reason, desc string) string {
	b, _ := json.Marshal(map[string]string{
		"AlarmName":        name,
		"AlarmDescription": desc,
		"NewStateValue":    state,
		"OldStateValue":    "OK",
		"NewStateReason":   reason,
		"Region":           "Asia Pacific (Tokyo)",
		"AWSAccountId":     "123456789012",
	})
	return string(b)
}

func TestFormatAlarmNotification(t *testing.T) {
	tests := []struct {
		name      string
		entity    events.SNSEntity
		wantColor int
		wantText  []string
	}{
		{
			name: "本番のALARMは赤で環境・状態・名前・理由・説明が分かる",
			entity: events.SNSEntity{
				TopicArn: prodTopicARN,
				Subject:  `ALARM: "soc-app-rds-cpu"`,
				Message:  alarmJSON("soc-app-rds-cpu", "ALARM", "Threshold Crossed: 2 datapoints", "RDSのCPUが80%を10分超えている"),
			},
			wantColor: colorAlarm,
			wantText:  []string{"本番", "ALARM", "soc-app-rds-cpu", "Threshold Crossed", "RDSのCPUが80%"},
		},
		{
			name: "stagingのOKは緑でstagingと分かる",
			entity: events.SNSEntity{
				TopicArn: stagingTopicARN,
				Message:  alarmJSON("soc-stg-target-5xx", "OK", "Threshold Crossed: back to normal", ""),
			},
			wantColor: colorOK,
			wantText:  []string{"staging", "OK", "soc-stg-target-5xx"},
		},
		{
			name: "アラームJSONでないメッセージは件名と本文先頭をそのまま載せる",
			entity: events.SNSEntity{
				TopicArn: prodTopicARN,
				Subject:  "ECS Deployment State Change",
				Message:  `{"detail-type":"ECS Deployment State Change","detail":{"eventName":"SERVICE_DEPLOYMENT_FAILED"}}`,
			},
			wantColor: colorOther,
			wantText:  []string{"本番", "ECS Deployment State Change", "SERVICE_DEPLOYMENT_FAILED"},
		},
		{
			name: "知らないトピックはトピック名を環境として出す",
			entity: events.SNSEntity{
				TopicArn: "arn:aws:sns:ap-northeast-1:123456789012:other-topic",
				Message:  "plain text",
			},
			wantColor: colorOther,
			wantText:  []string{"other-topic", "plain text"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			embed := FormatAlarmNotification(tt.entity)
			b, err := json.Marshal(embed)
			if err != nil {
				t.Fatal(err)
			}
			got := string(b)
			for _, want := range tt.wantText {
				if !strings.Contains(got, want) {
					t.Errorf("%q が含まれない: %s", want, got)
				}
			}
			if embed.Color != tt.wantColor {
				t.Errorf("color = %d, want %d", embed.Color, tt.wantColor)
			}
		})
	}
}

func TestFormatAlarmNotification_長い本文は切り詰める(t *testing.T) {
	embed := FormatAlarmNotification(events.SNSEntity{TopicArn: prodTopicARN, Message: strings.Repeat("あ", 5000)})
	if n := len([]rune(embed.Description)); n > 4096 {
		t.Errorf("Discord の上限(4096)を超えている: %d", n)
	}
}

func snsEvent(entities ...events.SNSEntity) events.SNSEvent {
	var ev events.SNSEvent
	for _, e := range entities {
		ev.Records = append(ev.Records, events.SNSEventRecord{EventSource: "aws:sns", SNS: e})
	}
	return ev
}

func TestAlarmRelay_Handle(t *testing.T) {
	alarm := events.SNSEntity{TopicArn: prodTopicARN, Message: alarmJSON("soc-app-rds-cpu", "ALARM", "r", "d")}
	tests := []struct {
		name    string
		status  int
		unset   bool
		wantErr bool
	}{
		{name: "投稿に成功すればnil", status: http.StatusNoContent},
		{name: "Discordが失敗したらerror", status: http.StatusInternalServerError, wantErr: true},
		{name: "Webhook未設定ならerror(黙って捨てない)", unset: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()

			var relay *AlarmRelay
			if !tt.unset {
				relay = &AlarmRelay{webhookURL: srv.URL, http: srv.Client()}
			}
			err := relay.Handle(context.Background(), snsEvent(alarm))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.unset {
				if !strings.Contains(body, "soc-app-rds-cpu") {
					t.Errorf("投稿本文にアラーム名が無い: %s", body)
				}
				if !strings.Contains(body, `"allowed_mentions":{"parse":[]}`) {
					t.Errorf("メンションを無効にしていない: %s", body)
				}
			}
		})
	}
}

func TestNewAlarmRelayFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{name: "未設定はnil", url: "", wantNil: true},
		{name: "Discordの形式でなければnil", url: "https://example.com/hook", wantNil: true},
		{name: "Discordの形式なら有効", url: "https://discord.com/api/webhooks/1/abc_DEF-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ALARM_DISCORD_WEBHOOK_URL", tt.url)
			if got := NewAlarmRelayFromEnv(); (got == nil) != tt.wantNil {
				t.Errorf("nil = %v, want %v", got == nil, tt.wantNil)
			}
		})
	}
}
