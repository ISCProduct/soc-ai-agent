package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"Backend/internal/queue"

	"github.com/hibiken/asynq"
)

// 再マッチングがリトライを使い切って失敗したときだけ、通知先を呼ぶ（SOCAIAGENT-954）。
// チャットの計算をその場で動かしていたときは失敗をメールで知らせていたので、キューに載せても知らせる。
func TestHandleMatchingRecalc_NotifiesOnlyOnLastAttempt(t *testing.T) {
	calcErr := errors.New("計算に失敗")
	tests := []struct {
		name       string
		calc       error
		retried    int
		known      bool
		wantNotify bool
	}{
		{"最後の試行で失敗したら知らせる", calcErr, 5, true, true},
		{"リトライが残っていれば知らせない", calcErr, 2, true, false},
		{"回数が分からなければ知らせない", calcErr, 0, false, false},
		{"成功したら知らせない", nil, 5, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore := queue.SetAttemptInfoForTest(func(context.Context) (int, int, bool) { return tt.retried, 5, tt.known })
			defer restore()
			type notified struct {
				userID    uint
				sessionID string
				err       error
			}
			var got []notified
			h := queue.HandleMatchingRecalcWithNotifyForTest(
				queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error { return tt.calc }),
				func(userID uint, sessionID string, err error) { got = append(got, notified{userID, sessionID, err}) })
			body, _ := json.Marshal(queue.MatchingRecalcPayload{UserID: 7, OrganizationID: 3, SessionID: "s1"})
			err := h(context.Background(), asynq.NewTask(queue.TaskMatchingRecalc, body))
			if !errors.Is(err, tt.calc) {
				t.Fatalf("err = %v, want %v（asynq にリトライさせるため計算のエラーをそのまま返す）", err, tt.calc)
			}
			if !tt.wantNotify {
				if len(got) != 0 {
					t.Fatalf("知らせた: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].userID != 7 || got[0].sessionID != "s1" || !errors.Is(got[0].err, calcErr) {
				t.Fatalf("通知 = %+v, want user=7 session=s1 の1回", got)
			}
		})
	}
}
