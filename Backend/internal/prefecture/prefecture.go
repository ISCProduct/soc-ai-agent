// Package prefecture は勤務地文字列の正規化と都道府県ヒント抽出（SOCAIAGENT-850）。
package prefecture

import (
	"strings"
	"unicode/utf8"
)

// Matches は企業所在地と希望勤務地の緩い一致。
func Matches(companyLocation, desired string) bool {
	a := Normalize(companyLocation)
	b := Normalize(desired)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.Contains(a, b) || strings.Contains(b, a)
}

// Normalize は都府県の有無や市区町村付きを吸収した比較用文字列。
func Normalize(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "　", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return ""
	}
	for _, suf := range []string{"都", "府", "県"} {
		if strings.HasSuffix(s, suf) && s != "京都" {
			base := strings.TrimSuffix(s, suf)
			if base != "" {
				return base
			}
		}
	}
	for _, p := range bases {
		if strings.HasPrefix(s, p) {
			return p
		}
	}
	return s
}

// ExtractHint は自由記述から都道府県っぽい勤務地を拾う。
// 「東京都以外」など否定に続く地名は希望として採用しない。
func ExtractHint(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	for _, full := range fullNames {
		if i := strings.Index(text, full); i >= 0 && !negatedAt(text, i, len(full)) {
			return full
		}
	}
	for _, base := range bases {
		if base == "京都" {
			if i := strings.Index(text, "京都"); i >= 0 && !strings.Contains(text, "東京都") && !negatedAt(text, i, len("京都")) {
				return "京都府"
			}
			continue
		}
		if i := strings.Index(text, base); i >= 0 && !negatedAt(text, i, len(base)) {
			return baseToFull(base)
		}
	}
	return ""
}

// negatedAt は地名の直後が「以外」「を除く」など、その地名を除外する言い方か。
// 「東京」+「都」のように接尾辞が続く場合は、接尾辞のあとを見る。
func negatedAt(text string, idx, nameLen int) bool {
	end := idx + nameLen
	rest := text[end:]
	for _, suf := range []string{"都", "府", "県"} {
		if strings.HasPrefix(rest, suf) {
			end += len(suf)
			rest = text[end:]
			break
		}
	}
	for _, neg := range []string{"以外", "を除く", "除く", "じゃなく", "ではなく", "でない"} {
		if strings.HasPrefix(rest, neg) {
			return true
		}
	}
	return false
}

func baseToFull(base string) string {
	if base == "北海道" {
		return "北海道"
	}
	if base == "東京" {
		return "東京都"
	}
	if base == "大阪" || base == "京都" {
		return base + "府"
	}
	if utf8.RuneCountInString(base) == 0 {
		return ""
	}
	return base + "県"
}

var bases = []string{
	"北海道",
	"青森", "岩手", "宮城", "秋田", "山形", "福島",
	"茨城", "栃木", "群馬", "埼玉", "千葉", "東京", "神奈川",
	"新潟", "富山", "石川", "福井", "山梨", "長野", "岐阜", "静岡", "愛知",
	"三重", "滋賀", "京都", "大阪", "兵庫", "奈良", "和歌山",
	"鳥取", "島根", "岡山", "広島", "山口",
	"徳島", "香川", "愛媛", "高知",
	"福岡", "佐賀", "長崎", "熊本", "大分", "宮崎", "鹿児島", "沖縄",
}

var fullNames = []string{
	"北海道",
	"青森県", "岩手県", "宮城県", "秋田県", "山形県", "福島県",
	"茨城県", "栃木県", "群馬県", "埼玉県", "千葉県", "東京都", "神奈川県",
	"新潟県", "富山県", "石川県", "福井県", "山梨県", "長野県", "岐阜県", "静岡県", "愛知県",
	"三重県", "滋賀県", "京都府", "大阪府", "兵庫県", "奈良県", "和歌山県",
	"鳥取県", "島根県", "岡山県", "広島県", "山口県",
	"徳島県", "香川県", "愛媛県", "高知県",
	"福岡県", "佐賀県", "長崎県", "熊本県", "大分県", "宮崎県", "鹿児島県", "沖縄県",
}
