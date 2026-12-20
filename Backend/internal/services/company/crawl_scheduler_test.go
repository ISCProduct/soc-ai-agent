package company

import (
	"Backend/internal/models"
	"testing"
	"time"
)

func TestComputeNextRun(t *testing.T) {
	loc := time.FixedZone("JST", 9*60*60)

	tests := []struct {
		name   string
		now    time.Time
		source models.CrawlSource
		want   string // RFC3339 in loc
	}{
		{
			name: "daily: 当日未到来なら当日",
			now:  time.Date(2024, 1, 15, 1, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "daily",
				ScheduleTime: "02:00",
			},
			want: "2024-01-15T02:00:00+09:00",
		},
		{
			name: "daily: 当日過ぎたら翌日",
			now:  time.Date(2024, 1, 15, 3, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "daily",
				ScheduleTime: "02:00",
			},
			want: "2024-01-16T02:00:00+09:00",
		},
		{
			name: "weekly: 同曜日で時刻過ぎたら翌週",
			now:  time.Date(2024, 1, 15, 3, 0, 0, 0, loc), // Monday
			source: models.CrawlSource{
				ScheduleType: "weekly",
				ScheduleDay:  int(time.Monday),
				ScheduleTime: "02:00",
			},
			want: "2024-01-22T02:00:00+09:00",
		},
		{
			name: "monthly: 同月内で未到来",
			now:  time.Date(2024, 1, 10, 1, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "monthly",
				ScheduleDay:  15,
				ScheduleTime: "02:00",
			},
			want: "2024-01-15T02:00:00+09:00",
		},
		{
			name: "monthly: 31日指定で1月末→2月末(29日・閏年)",
			now:  time.Date(2024, 1, 31, 3, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "monthly",
				ScheduleDay:  31,
				ScheduleTime: "02:00",
			},
			want: "2024-02-29T02:00:00+09:00",
		},
		{
			name: "monthly: 31日指定で1月末→2月末(28日・平年)",
			now:  time.Date(2023, 1, 31, 3, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "monthly",
				ScheduleDay:  31,
				ScheduleTime: "02:00",
			},
			want: "2023-02-28T02:00:00+09:00",
		},
		{
			name: "monthly: 3/31 過ぎ → 4/30（5月スキップしない）",
			now:  time.Date(2024, 3, 31, 3, 0, 0, 0, loc),
			source: models.CrawlSource{
				ScheduleType: "monthly",
				ScheduleDay:  31,
				ScheduleTime: "02:00",
			},
			want: "2024-04-30T02:00:00+09:00",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := computeNextRun(tt.now, &tt.source)
			if got == nil {
				t.Fatal("computeNextRun returned nil")
			}
			if got.Format(time.RFC3339) != tt.want {
				t.Fatalf("got %s, want %s", got.Format(time.RFC3339), tt.want)
			}
		})
	}
}

func TestComputeNextRun_InvalidTime(t *testing.T) {
	now := time.Now()
	if got := computeNextRun(now, &models.CrawlSource{ScheduleType: "daily", ScheduleTime: "bad"}); got != nil {
		t.Fatalf("expected nil for invalid time, got %v", got)
	}
	if got := computeNextRun(now, nil); got != nil {
		t.Fatalf("expected nil for nil source, got %v", got)
	}
}

// schedule_time は日本時間（SOCAIAGENT-1029）。本番のコンテナは UTC なので now は UTC で届く。
// 日付・曜日・月末も日本時間で決まることを、日付をまたぐ境界で確かめる。
func TestComputeNextRun_InterpretsScheduleAsJST(t *testing.T) {
	tests := []struct {
		name   string
		now    time.Time // UTC
		source models.CrawlSource
		want   string // 日本時間の RFC3339
	}{
		{
			name:   "daily: 日本時間の当日の時刻を過ぎたら翌日",
			now:    time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), // 12-20 09:00 JST
			source: models.CrawlSource{ScheduleType: "daily", ScheduleTime: "05:30"},
			want:   "2026-12-21T05:30:00+09:00",
		},
		{
			name:   "daily: UTC では前日でも日本時間では当日",
			now:    time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC), // 12-20 05:00 JST
			source: models.CrawlSource{ScheduleType: "daily", ScheduleTime: "05:30"},
			want:   "2026-12-20T05:30:00+09:00",
		},
		{
			name:   "daily: ちょうどの時刻なら翌日",
			now:    time.Date(2026, 12, 19, 20, 30, 0, 0, time.UTC), // 12-20 05:30 JST
			source: models.CrawlSource{ScheduleType: "daily", ScheduleTime: "05:30"},
			want:   "2026-12-21T05:30:00+09:00",
		},
		{
			name:   "daily: 日本時間 00:00 ちょうど（UTC では前日 15:00）",
			now:    time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC), // 12-20 00:00 JST
			source: models.CrawlSource{ScheduleType: "daily", ScheduleTime: "03:00"},
			want:   "2026-12-20T03:00:00+09:00",
		},
		{
			// UTC の日付で組み立てると 12-20 00:00 JST になり、1日足しても now より前（過去）になる。
			name:   "daily: 日本時間 00:30 に 00:00 設定なら翌日（UTC の日付で組み立てると過去になる）",
			now:    time.Date(2026, 12, 20, 15, 30, 0, 0, time.UTC), // 12-21 00:30 JST
			source: models.CrawlSource{ScheduleType: "daily", ScheduleTime: "00:00"},
			want:   "2026-12-22T00:00:00+09:00",
		},
		{
			name:   "weekly: UTC では日曜、日本時間では月曜",
			now:    time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC), // 12-21(月) 01:00 JST
			source: models.CrawlSource{ScheduleType: "weekly", ScheduleDay: int(time.Monday), ScheduleTime: "03:00"},
			want:   "2026-12-21T03:00:00+09:00",
		},
		{
			name:   "monthly: UTC では1月末、日本時間では2月",
			now:    time.Date(2024, 1, 31, 18, 0, 0, 0, time.UTC), // 2024-02-01 03:00 JST
			source: models.CrawlSource{ScheduleType: "monthly", ScheduleDay: 31, ScheduleTime: "02:00"},
			want:   "2024-02-29T02:00:00+09:00",
		},
		{
			name:   "monthly: UTC では12月末、日本時間では翌年1月",
			now:    time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC), // 2027-01-01 01:00 JST
			source: models.CrawlSource{ScheduleType: "monthly", ScheduleDay: 1, ScheduleTime: "03:00"},
			want:   "2027-01-01T03:00:00+09:00",
		},
		{
			name:   "monthly: 日本時間 1/1 00:30 に毎月1日 00:00 設定なら2月1日（UTC の月で組み立てると過去になる）",
			now:    time.Date(2026, 12, 31, 15, 30, 0, 0, time.UTC), // 2027-01-01 00:30 JST
			source: models.CrawlSource{ScheduleType: "monthly", ScheduleDay: 1, ScheduleTime: "00:00"},
			want:   "2027-02-01T00:00:00+09:00",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := time.Parse(time.RFC3339, tt.want)
			if err != nil {
				t.Fatal(err)
			}
			got := computeNextRun(tt.now, &tt.source)
			if got == nil {
				t.Fatal("computeNextRun returned nil")
			}
			if !got.After(tt.now) {
				t.Fatalf("次回 %s が now %s より後になっていない", got.Format(time.RFC3339), tt.now.Format(time.RFC3339))
			}
			if !got.Equal(want) {
				t.Fatalf("got %s, want %s", got.Format(time.RFC3339), tt.want)
			}
		})
	}
}

// 同じ瞬間なら、now がどの時刻帯で届いても（コンテナの TZ に依らず）同じ次回時刻になる。
// 時刻帯は FixedZone なので、コンテナに tzdata が無くても動く。
// 日本時間より進んだ時刻帯（+14）で日付・曜日が先に進んでいる瞬間も入れ、now を日本時間に直さない実装を落とす。
func TestComputeNextRun_IndependentOfNowLocation(t *testing.T) {
	tests := []struct {
		name    string
		instant time.Time
		source  models.CrawlSource
		want    string // 日本時間の RFC3339
	}{
		{
			name:    "daily: 日本時間 05:00",
			instant: time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC), // 12-20 05:00 JST
			source:  models.CrawlSource{ScheduleType: "daily", ScheduleTime: "05:30"},
			want:    "2026-12-20T05:30:00+09:00",
		},
		{
			name:    "daily: +14 では翌日、日本時間では当日の 20:00",
			instant: time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC), // 12-20 20:00 JST / 12-21 01:00 +14
			source:  models.CrawlSource{ScheduleType: "daily", ScheduleTime: "21:00"},
			want:    "2026-12-20T21:00:00+09:00",
		},
		{
			name:    "weekly: +14 では月曜、日本時間では日曜",
			instant: time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC), // 12-20(日) 20:00 JST / 12-21(月) 01:00 +14
			source:  models.CrawlSource{ScheduleType: "weekly", ScheduleDay: int(time.Sunday), ScheduleTime: "21:00"},
			want:    "2026-12-20T21:00:00+09:00",
		},
	}
	locs := []*time.Location{
		time.UTC,
		time.FixedZone("JST", 9*60*60),
		time.FixedZone("EST", -5*60*60),
		time.FixedZone("LINT", 14*60*60),
	}
	for _, tt := range tests {
		want, err := time.Parse(time.RFC3339, tt.want)
		if err != nil {
			t.Fatal(err)
		}
		for _, loc := range locs {
			t.Run(tt.name+"/"+loc.String(), func(t *testing.T) {
				got := computeNextRun(tt.instant.In(loc), &tt.source)
				if got == nil || !got.Equal(want) {
					t.Fatalf("got %v, want %s", got, tt.want)
				}
			})
		}
	}
}
