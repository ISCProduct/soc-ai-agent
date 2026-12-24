package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

// AlarmRelay は CloudWatch アラームの SNS 通知を Discord の Webhook へ投稿する。
//
// AWS Chatbot は Discord に対応しておらず、SNS から Discord の Webhook へ直接 HTTPS 購読もできない
// （Discord は SNS の購読確認と本文の形式を受けられない）ため、Lambda で組み直して送る。
type AlarmRelay struct {
	webhookURL string
	http       *http.Client
}

// ErrAlarmRelayNotConfigured は Webhook 未設定で SNS 通知を受けたときのエラー。
// 成功扱いにするとアラームが黙って捨てられるので、Lambda のエラーにして気付けるようにする。
var ErrAlarmRelayNotConfigured = errors.New("ALARM_DISCORD_WEBHOOK_URL is not configured")

// NewAlarmRelayFromEnv は ALARM_DISCORD_WEBHOOK_URL が Discord の Webhook 形式でなければ nil を返す。
func NewAlarmRelayFromEnv() *AlarmRelay {
	hook := strings.TrimSpace(os.Getenv("ALARM_DISCORD_WEBHOOK_URL"))
	if hook == "" {
		return nil
	}
	if !webhookPattern.MatchString(hook) {
		// 値そのもの(トークン入り)はログに出さない。
		log.Printf("[Alarm] ALARM_DISCORD_WEBHOOK_URL が Discord の Webhook URL の形式ではありません")
		return nil
	}
	return &AlarmRelay{
		webhookURL: hook,
		http: &http.Client{
			Timeout: 5 * time.Second,
			// リダイレクト先へ Webhook のトークンごと送らない。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Handle は SNS イベントの各レコードを Discord へ投稿する。
// 失敗は error で返す（SNS→Lambda の非同期呼び出しは Lambda 側で再試行される）。
func (r *AlarmRelay) Handle(ctx context.Context, ev events.SNSEvent) error {
	if r == nil {
		log.Printf("[Alarm] relay failed: %v", ErrAlarmRelayNotConfigured)
		return ErrAlarmRelayNotConfigured
	}
	for _, rec := range ev.Records {
		embed := FormatAlarmNotification(rec.SNS)
		err := postDiscordWebhook(ctx, r.http, r.webhookURL, map[string]any{
			"username":         "AWS Alarm",
			"embeds":           []AlarmEmbed{embed},
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
		if err != nil {
			log.Printf("[Alarm] relay failed: topic=%s: %v", topicName(rec.SNS.TopicArn), err)
			return err
		}
		log.Printf("[Alarm] relayed title=%q", embed.Title)
	}
	return nil
}

// Discord の embed の色。
const (
	colorAlarm = 0xE74C3C
	colorOK    = 0x2ECC71
	colorOther = 0x95A5A6
)

// AlarmEmbed は Discord の embed（使う項目だけ）。
type AlarmEmbed struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Color       int    `json:"color"`
}

// cloudWatchAlarm は CloudWatch アラームが SNS へ送る JSON のうち使う項目。
type cloudWatchAlarm struct {
	AlarmName        string `json:"AlarmName"`
	AlarmDescription string `json:"AlarmDescription"`
	NewStateValue    string `json:"NewStateValue"`
	NewStateReason   string `json:"NewStateReason"`
}

// FormatAlarmNotification は SNS のメッセージを embed にする。
// アラーム JSON でないもの（EventBridge 由来のイベント等）は件名と本文先頭を整形せずに載せる。
func FormatAlarmNotification(sns events.SNSEntity) AlarmEmbed {
	env := environmentOf(sns.TopicArn)
	var a cloudWatchAlarm
	if err := json.Unmarshal([]byte(sns.Message), &a); err != nil || a.AlarmName == "" || a.NewStateValue == "" {
		return AlarmEmbed{
			Title:       truncate(fmt.Sprintf("[%s] %s", env, firstNonEmpty(sns.Subject, "SNS 通知")), 250),
			Description: truncate(sns.Message, 4000),
			Color:       colorOther,
		}
	}
	color := colorOther
	switch a.NewStateValue {
	case "ALARM":
		color = colorAlarm
	case "OK":
		color = colorOK
	}
	desc := "理由: " + a.NewStateReason
	if a.AlarmDescription != "" {
		desc = a.AlarmDescription + "\n" + desc
	}
	return AlarmEmbed{
		Title:       truncate(fmt.Sprintf("[%s] %s: %s", env, a.NewStateValue, a.AlarmName), 250),
		Description: truncate(desc, 4000),
		Color:       color,
	}
}

// environmentOf はトピック名の接頭辞から環境を決める（soc-app-* = 本番、soc-stg-* = staging）。
func environmentOf(topicARN string) string {
	name := topicName(topicARN)
	switch {
	case strings.HasPrefix(name, "soc-app-"):
		return "本番"
	case strings.HasPrefix(name, "soc-stg-"):
		return "staging"
	}
	return firstNonEmpty(name, "不明")
}

func topicName(topicARN string) string {
	return topicARN[strings.LastIndex(topicARN, ":")+1:]
}
