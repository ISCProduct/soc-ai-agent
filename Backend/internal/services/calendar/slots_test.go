package calendar

import (
	"slices"
	"testing"
	"time"

	"Backend/internal/models"
)

var jst = time.FixedZone("JST", 9*60*60)

func at(day, hour, minute int) time.Time {
	// 2027-01-04 は月曜日
	return time.Date(2027, 1, day, hour, minute, 0, 0, jst)
}

func starts(slots []Interval) []string {
	out := make([]string, len(slots))
	for i, s := range slots {
		out[i] = s.Start.In(jst).Format("01/02 15:04")
	}
	return out
}

func TestCandidateSlots(t *testing.T) {
	hours := DefaultHours()
	cases := []struct {
		name      string
		from, to  time.Time
		duration  time.Duration
		hours     Hours
		busy      []Interval
		notBefore time.Time
		limit     int
		want      []string
	}{
		{
			name: "時間帯の中だけを30分刻みで作る",
			from: at(4, 0, 0), to: at(5, 0, 0), duration: 60 * time.Minute, hours: hours, limit: 100,
			want: []string{"01/04 09:00", "01/04 09:30", "01/04 10:00", "01/04 10:30", "01/04 11:00", "01/04 11:30",
				"01/04 12:00", "01/04 12:30", "01/04 13:00", "01/04 13:30", "01/04 14:00", "01/04 14:30",
				"01/04 15:00", "01/04 15:30", "01/04 16:00", "01/04 16:30", "01/04 17:00"},
		},
		{
			name: "面接官2人の予定を重ねて、どちらかが埋まっていれば外す",
			from: at(4, 9, 0), to: at(4, 13, 0), duration: 60 * time.Minute, hours: hours, limit: 100,
			busy: []Interval{
				{Start: at(4, 9, 30), End: at(4, 10, 0)},  // 面接官A
				{Start: at(4, 11, 0), End: at(4, 11, 15)}, // 面接官B
			},
			want: []string{"01/04 10:00", "01/04 11:30", "01/04 12:00"},
		},
		{
			name: "予定の終わりちょうどから始められる",
			from: at(4, 9, 0), to: at(4, 11, 0), duration: 60 * time.Minute, hours: hours, limit: 100,
			busy: []Interval{{Start: at(4, 9, 0), End: at(4, 10, 0)}},
			want: []string{"01/04 10:00"},
		},
		{
			name: "土日は作らない",
			from: at(8, 17, 0), to: at(11, 10, 0), duration: 60 * time.Minute, hours: hours, limit: 100,
			want: []string{"01/08 17:00", "01/11 09:00"},
		},
		{
			name: "notBefore より前は作らない",
			from: at(4, 0, 0), to: at(5, 0, 0), duration: 60 * time.Minute, hours: hours, limit: 100,
			notBefore: at(4, 16, 10),
			want:      []string{"01/04 16:30", "01/04 17:00"},
		},
		{
			// 1日17枠 × 5日 = 85枠。上限 10 なら1日2枠ずつ、その日の中で間をあけて選ぶ（最初の日に偏らない）
			name: "上限を超えたら日ごとに散らす",
			from: at(4, 0, 0), to: at(9, 0, 0), duration: 60 * time.Minute, hours: hours, limit: 10,
			want: []string{"01/04 09:00", "01/04 13:00", "01/05 09:00", "01/05 13:00", "01/06 09:00", "01/06 13:00",
				"01/07 09:00", "01/07 13:00", "01/08 09:00", "01/08 13:00"},
		},
		{
			name: "日数が上限より多ければ1日1枠で上限まで",
			from: at(4, 0, 0), to: at(9, 0, 0), duration: 60 * time.Minute, hours: hours, limit: 3,
			want: []string{"01/04 09:00", "01/05 09:00", "01/06 09:00"},
		},
		{
			name: "UTC で渡しても企業のタイムゾーンの時間帯で作る",
			from: at(4, 9, 0).UTC(), to: at(4, 11, 0).UTC(), duration: 60 * time.Minute, hours: hours, limit: 100,
			want: []string{"01/04 09:00", "01/04 09:30", "01/04 10:00"},
		},
		{
			name: "別のタイムゾーンの企業（ニューヨーク 9〜10 時 = JST 23〜24 時）",
			from: at(4, 0, 0), to: at(6, 0, 0), duration: 30 * time.Minute, limit: 100,
			hours: func() Hours {
				h, err := HoursFromSetting(&models.CompanySchedulingSetting{Weekdays: "1", StartMinute: 9 * 60, EndMinute: 10 * 60, TimeZone: "America/New_York"})
				if err != nil {
					t.Fatal(err)
				}
				return h
			}(),
			want: []string{"01/04 23:00", "01/04 23:30"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := starts(CandidateSlots(tc.from, tc.to, tc.duration, tc.hours, tc.busy, tc.notBefore, tc.limit))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v\nwant %v", got, tc.want)
			}
		})
	}
}

func TestHoursFromSetting(t *testing.T) {
	if _, err := HoursFromSetting(&models.CompanySchedulingSetting{Weekdays: "1,7", StartMinute: 540, EndMinute: 1080, TimeZone: "Asia/Tokyo"}); err == nil {
		t.Fatal("曜日 7 は不正")
	}
	if _, err := HoursFromSetting(&models.CompanySchedulingSetting{Weekdays: "1", StartMinute: 540, EndMinute: 1080, TimeZone: "Mars/Base"}); err == nil {
		t.Fatal("読めないタイムゾーンは不正")
	}
	h, err := HoursFromSetting(nil)
	if err != nil || len(h.Weekdays) != 5 || h.StartMinute != 540 || h.EndMinute != 1080 || h.Location.String() != "Asia/Tokyo" {
		t.Fatalf("既定値が違う: %+v %v", h, err)
	}
}
