package maintenance

import (
	"errors"
	"testing"
	"time"
)

// 未ログインの問い合わせは作成から90日で消す（SOCAIAGENT-895）。ログイン中の分は退会の物理削除で消える。
func TestGuestContactInquiryPurger_Run(t *testing.T) {
	errDB := errors.New("db down")
	cases := []struct {
		name             string
		results          []fakeResult
		wantDeleted      int64
		wantLimitReached bool
		wantErr          error
		wantCalls        int
		wantLog          string // 出るログの level。出ない場合は空
	}{
		{name: "期限切れが無ければ何も消さずログも出さない", wantCalls: 1},
		{name: "期限切れを消して件数をログに出す", results: []fakeResult{{n: 4}}, wantDeleted: 4, wantCalls: 1, wantLog: "INFO"},
		{
			name:    "バッチが上限ちょうどなら次のバッチも流す",
			results: []fakeResult{{n: purgeBatchSize}, {n: 2}}, wantDeleted: purgeBatchSize + 2, wantCalls: 2, wantLog: "INFO",
		},
		{
			name:    "1回の上限まで消してまだ残れば警告して翌日に回す",
			results: repeat(fakeResult{n: purgeBatchSize}, purgeMaxBatches+1), wantDeleted: purgeBatchSize*purgeMaxBatches + 1,
			wantLimitReached: true, wantCalls: purgeMaxBatches + 1, wantLog: "WARN",
		},
		{name: "失敗はログに残す", results: []fakeResult{{err: errDB}}, wantErr: errDB, wantCalls: 1, wantLog: "ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &fakeDeleter{results: tc.results}
			logger, buf := newTestLogger()
			p := NewGuestContactInquiryPurger(d, logger)
			p.sleep = func(time.Duration) {}

			results := p.Run(testNow)
			if len(results) != 1 {
				t.Fatalf("結果の件数 = %d, want 1", len(results))
			}
			r := results[0]
			if r.Target != "contact_inquiries" || r.Deleted != tc.wantDeleted || r.LimitReached != tc.wantLimitReached || !errors.Is(r.Err, tc.wantErr) {
				t.Errorf("result = %+v", r)
			}
			if len(d.cutoffs) != tc.wantCalls {
				t.Errorf("DeleteExpired の呼び出し回数 = %d, want %d", len(d.cutoffs), tc.wantCalls)
			}
			// 境界は実行時刻のちょうど90日前
			if want := testNow.Add(-90 * 24 * time.Hour); d.cutoffs[0] != want {
				t.Errorf("cutoff = %v, want %v", d.cutoffs[0], want)
			}
			logs := parseLogs(t, buf)
			switch {
			case tc.wantLog == "" && len(logs) != 0:
				t.Errorf("ログが出ている: %v", logs)
			case tc.wantLog != "" && (len(logs) != 1 || logs[0]["level"] != tc.wantLog || logs[0]["target"] != "contact_inquiries"):
				t.Errorf("ログ = %v, want level=%s target=contact_inquiries", logs, tc.wantLog)
			}
		})
	}
}
