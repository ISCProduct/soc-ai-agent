package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"Backend/internal/openai"
)

// SOCAIAGENT-1084: エラーの再試行は openai クライアント内側に任せ、外側は空応答のときだけ再試行する。
func TestAICallWithRetries_呼び出し回数(t *testing.T) {
	apiErr := errors.New("upstream 500")
	tests := []struct {
		name      string
		responses []string // i 回目の応答。範囲外は空応答
		errs      []error  // i 回目のエラー。範囲外は nil
		cancel    bool     // 1回目の後に ctx をキャンセルする
		wantCalls int
		wantResp  string
		wantErr   error  // errors.Is で比べる
		wantMsg   string // エラー文言で比べる
	}{
		{name: "エラーは1回で返す", errs: []error{apiErr}, wantCalls: 1, wantErr: apiErr},
		{name: "空応答が続くと4回で止まる", wantCalls: 4, wantMsg: "empty response"},
		{name: "1回目が空で2回目が成功", responses: []string{" ", "次の質問"}, wantCalls: 2, wantResp: "次の質問"},
		{name: "空のあとエラーなら再試行しない", errs: []error{nil, apiErr}, wantCalls: 2, wantErr: apiErr},
		{name: "伏字の準備失敗は再試行しない", errs: []error{openai.ErrInputGuardFailed}, wantCalls: 1, wantErr: openai.ErrInputGuardFailed},
		{name: "待ちの間に ctx がキャンセル", cancel: true, wantCalls: 1, wantErr: context.Canceled},
		{name: "成功は1回", responses: []string{"質問"}, wantCalls: 1, wantResp: "質問"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			origCall, origBackoffs := aiResponsesCall, aiRetryBackoffs
			t.Cleanup(func() { aiResponsesCall, aiRetryBackoffs = origCall, origBackoffs })
			aiRetryBackoffs = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
			if tt.cancel {
				aiRetryBackoffs = []time.Duration{time.Hour, time.Hour, time.Hour}
			}
			aiResponsesCall = func(_ *ChatService, _ context.Context, _ string) (string, error) {
				i := calls
				calls++
				if tt.cancel {
					cancel()
				}
				var resp string
				var err error
				if i < len(tt.responses) {
					resp = tt.responses[i]
				}
				if i < len(tt.errs) {
					err = tt.errs[i]
				}
				return resp, err
			}

			got, err := (&ChatService{}).aiCallWithRetries(ctx, "プロンプト")
			if calls != tt.wantCalls {
				t.Errorf("呼び出し回数 = %d, want %d", calls, tt.wantCalls)
			}
			if got != tt.wantResp {
				t.Errorf("resp = %q, want %q", got, tt.wantResp)
			}
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v, want %v", err, tt.wantErr)
				}
			case tt.wantMsg != "":
				if err == nil || err.Error() != tt.wantMsg {
					t.Errorf("err = %v, want %q", err, tt.wantMsg)
				}
			case err != nil:
				t.Errorf("err = %v, want nil", err)
			}
		})
	}
}
