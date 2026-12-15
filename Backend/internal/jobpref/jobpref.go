// Package jobpref は、チャット診断で本人が伝えた希望（職種・事業の分野・勤務地）を扱う（SOCAIAGENT-850）。
//
// 自由入力からの抽出は辞書とルールだけで行う（外部 LLM に送らない）。
// 推薦では、企業ごとに希望への適合を「満たす／不明／満たさない」で判定し、
// 「適合の段階 → 志向の近さ（match_score）」の順に並べる。希望外の企業も除外しない。
//
// 分野は既存の companies.industry（業種の選択肢）で判定する。分野タグは新設しない。
// 課金・プラン・掲載優先度はどこにも使わない。
package jobpref

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Enabled は、希望の段で並べるか。MATCHING_PREFERENCE_TIER=off で従来の並び（志向の近さ＋職種の加点）に戻る。
func Enabled() bool { return os.Getenv("MATCHING_PREFERENCE_TIER") != "off" }

// Any は保存値で「こだわらない」を表す。空文字は「まだ聞いていない」。
const Any = "*"

// JoinStored は、希望の一覧を保存値にする。空なら「こだわらない」。
func JoinStored(values []string) string {
	if len(values) == 0 {
		return Any
	}
	return strings.Join(values, ",")
}

// SplitStored は保存値を希望の一覧にする。未回答・こだわらないは nil（条件にしない）。
func SplitStored(stored string) []string {
	if stored == "" || stored == Any {
		return nil
	}
	return strings.Split(stored, ",")
}

// Preference は推薦に使う希望。空の項目は条件にしない。
type Preference struct {
	JobCategoryID uint
	JobName       string
	Industries    []string
	Prefectures   []string
	// UpdatedAt は希望を最後に保存した時刻。推薦の計算より新しければ、保存済みの判定は古い希望のもの。
	UpdatedAt time.Time
}

// Specified は、段で並べるか。分野か勤務地を指定したときだけ。
// どちらも「こだわらない」なら、職種を選んでいても従来どおり（志向の近さ＋職種の加点）で並べる。
func (p Preference) Specified() bool {
	return len(p.Industries) > 0 || len(p.Prefectures) > 0
}

// Item は希望の項目。
type Item string

const (
	ItemJob      Item = "job"
	ItemIndustry Item = "industry"
	ItemLocation Item = "location"
)

// Status は1項目の適合。
type Status string

const (
	Met     Status = "met"
	Unknown Status = "unknown" // 企業側にデータがなく確かめられない
	Unmet   Status = "unmet"
)

// Check は1項目の判定結果。
type Check struct {
	Item   Item
	Status Status
	// Value は判定に使った値（職種=職種 ID、分野=企業の業種、勤務地=本社所在地の都道府県）。確かめられないときは空。
	// 保存（EncodeChecks）には含めない。EncodeBasis で別に保存する（SOCAIAGENT-977）。
	Value string
}

// Tier は推薦の段。値が大きいほど上に並ぶ。希望が無いセッションは全社 TierNone（従来の並び）。
type Tier int

const (
	TierNone    Tier = 0
	TierUnmet   Tier = 1 // 希望の条件外
	TierUnknown Tier = 2 // 希望を確かめられない
	TierMet     Tier = 3 // 希望に合う
)

// Evaluate は企業1社の適合を判定する。
//
// 職種は、募集が見つかれば「満たす」、見つからなければ「不明」（募集データが無いだけかもしれないので条件外にしない）。
// 分野は、企業側の業種が選択肢の値でなければ「不明」、選択肢の値で違えば「満たさない」。
// 勤務地は企業の本社所在地（companies.location）で判定し、都道府県が読めなければ「不明」。
// 1項目でも満たさなければ条件外、満たさない項目が無く不明があれば「確かめられない」。
func Evaluate(p Preference, industry, location string, hiring bool) (Tier, []Check) {
	if !p.Specified() {
		return TierNone, nil
	}
	var checks []Check
	if p.JobCategoryID != 0 {
		st := Unknown
		if hiring {
			st = Met
		}
		checks = append(checks, Check{ItemJob, st, strconv.FormatUint(uint64(p.JobCategoryID), 10)})
	}
	if len(p.Industries) > 0 {
		c := Check{Item: ItemIndustry, Status: industryStatus(p.Industries, industry)}
		if c.Status != Unknown {
			c.Value = strings.TrimSpace(industry)
		}
		checks = append(checks, c)
	}
	if len(p.Prefectures) > 0 {
		pref := PrefectureOf(location)
		checks = append(checks, Check{ItemLocation, locationStatus(p.Prefectures, pref), pref})
	}
	tier := TierMet
	for _, c := range checks {
		switch c.Status {
		case Unmet:
			return TierUnmet, checks
		case Unknown:
			tier = TierUnknown
		}
	}
	return tier, checks
}

// industryStatus は分野の判定。企業側の業種が選択肢（Industries）の値でなければ、
// 正規化されていない古いデータかもしれないので「違う」と断定せず「確かめられない」にする。
func industryStatus(wanted []string, industry string) Status {
	industry = strings.TrimSpace(industry)
	if !slices.Contains(Industries, industry) {
		return Unknown
	}
	if slices.Contains(wanted, industry) {
		return Met
	}
	return Unmet
}

func locationStatus(wanted []string, pref string) Status {
	if pref == "" {
		return Unknown
	}
	for _, w := range wanted {
		if pref == w {
			return Met
		}
	}
	return Unmet
}

// EncodeChecks は判定を保存用の短い文字列にする（例: job=met,location=unmet）。
func EncodeChecks(checks []Check) string {
	parts := make([]string, 0, len(checks))
	for _, c := range checks {
		parts = append(parts, string(c.Item)+"="+string(c.Status))
	}
	return strings.Join(parts, ",")
}

// DecodeChecks は EncodeChecks の逆。読めない要素は捨てる。
func DecodeChecks(s string) []Check {
	if s == "" {
		return nil
	}
	var out []Check
	for _, part := range strings.Split(s, ",") {
		item, status, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		c := Check{Item: Item(item), Status: Status(status)}
		if !validItem(c.Item) || !validStatus(c.Status) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// EncodeBasis は、判定に使った値を保存用の文字列にする（例: job=12,industry=IT・ソフトウェア,location=東京都）。
// 段で並べた判定は常に job= を持つ（職種を選んでいなければ job=0）。段で並べないときは空。
// 業種は Industries の選択肢、都道府県は固定名なので「,」「=」を含まない（選択肢外の業種は確かめられないとして空）。
func EncodeBasis(p Preference, checks []Check) string {
	if len(checks) == 0 {
		return ""
	}
	parts := []string{string(ItemJob) + "=" + strconv.FormatUint(uint64(p.JobCategoryID), 10)}
	for _, c := range checks {
		if c.Item != ItemJob {
			parts = append(parts, string(c.Item)+"="+c.Value)
		}
	}
	return strings.Join(parts, ",")
}

// DecodeBasis は EncodeBasis の逆。空（修正前に計算した行・段なし）は nil。読めない要素は捨てる。
func DecodeBasis(s string) map[Item]string {
	if s == "" {
		return nil
	}
	out := map[Item]string{}
	for _, part := range strings.Split(s, ",") {
		item, value, ok := strings.Cut(part, "=")
		if ok && validItem(Item(item)) {
			out[Item(item)] = value
		}
	}
	return out
}

func validItem(i Item) bool { return i == ItemJob || i == ItemIndustry || i == ItemLocation }
func validStatus(s Status) bool {
	return s == Met || s == Unknown || s == Unmet
}
