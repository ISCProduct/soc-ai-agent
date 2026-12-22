package calendar

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	// 本番のイメージに tzdata が無くても、面接を入れてよい時間帯のタイムゾーンを読めるようにする。
	_ "time/tzdata"

	"Backend/internal/models"
)

// Interval は時間の区間 [Start, End)。
type Interval struct {
	Start time.Time
	End   time.Time
}

func (iv Interval) overlaps(start, end time.Time) bool {
	return iv.Start.Before(end) && start.Before(iv.End)
}

// slotStep は候補の開始時刻の刻み。
const slotStep = 30 * time.Minute

// Hours は面接を入れてよい時間帯（企業ごと）。
type Hours struct {
	Weekdays    []time.Weekday
	StartMinute int
	EndMinute   int
	Location    *time.Location
}

// DefaultHours は設定が無い企業の時間帯（平日 9〜18 時 JST）。
func DefaultHours() Hours {
	loc, _ := time.LoadLocation("Asia/Tokyo")
	return Hours{
		Weekdays:    []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
		StartMinute: 9 * 60,
		EndMinute:   18 * 60,
		Location:    loc,
	}
}

// HoursFromSetting は保存した設定を Hours にする。nil なら既定値。
func HoursFromSetting(s *models.CompanySchedulingSetting) (Hours, error) {
	if s == nil {
		return DefaultHours(), nil
	}
	loc, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return Hours{}, fmt.Errorf("タイムゾーンを読めません: %w", err)
	}
	h := Hours{StartMinute: s.StartMinute, EndMinute: s.EndMinute, Location: loc}
	for _, f := range strings.Split(s.Weekdays, ",") {
		d, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || d < 0 || d > 6 {
			return Hours{}, fmt.Errorf("曜日の値が正しくありません: %q", s.Weekdays)
		}
		h.Weekdays = append(h.Weekdays, time.Weekday(d))
	}
	return h, nil
}

// CandidateSlots は面接官全員の予定が入っていない時間から、面接の候補を作る。
//
//   - 候補は企業の時間帯（曜日・開始〜終了、そのタイムゾーン）の中だけ。開始は時間帯の開始から 30 分刻み
//   - [from, to) の範囲に収まり、notBefore 以降に始まるものだけ
//   - busy は面接官全員分をまとめて渡す（どれか1人でも埋まっていれば候補にしない）
//   - limit を超えるときは、期間の最初の数日に偏らないよう、空きのある日ごとに同じ数ずつ、その日の中で間をあけて選ぶ
func CandidateSlots(from, to time.Time, duration time.Duration, hours Hours, busy []Interval, notBefore time.Time, limit int) []Interval {
	var days [][]Interval
	total := 0
	if duration <= 0 || !from.Before(to) || hours.Location == nil || limit <= 0 {
		return nil
	}
	loc := hours.Location
	first := from.In(loc)
	for day := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc); day.Before(to); day = day.AddDate(0, 0, 1) {
		if !slices.Contains(hours.Weekdays, day.Weekday()) {
			continue
		}
		// 夏時間のあるタイムゾーンでも、その日の壁時計の時刻で作る（Add だと切り替わりの日にずれる）。
		dayEnd := time.Date(day.Year(), day.Month(), day.Day(), 0, hours.EndMinute, 0, 0, loc)
		var free []Interval
		for m := hours.StartMinute; ; m += int(slotStep / time.Minute) {
			start := time.Date(day.Year(), day.Month(), day.Day(), 0, m, 0, 0, loc)
			end := start.Add(duration)
			if end.After(dayEnd) {
				break
			}
			if start.Before(from) || end.After(to) || start.Before(notBefore) {
				continue
			}
			if slices.ContainsFunc(busy, func(b Interval) bool { return b.overlaps(start, end) }) {
				continue
			}
			free = append(free, Interval{Start: start, End: end})
		}
		if len(free) > 0 {
			days = append(days, free)
			total += len(free)
		}
	}
	if total <= limit {
		return slices.Concat(days...)
	}
	perDay := max(1, limit/len(days))
	var out []Interval
	for _, free := range days {
		n := min(perDay, len(free))
		for k := range n {
			out = append(out, free[k*len(free)/n])
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
