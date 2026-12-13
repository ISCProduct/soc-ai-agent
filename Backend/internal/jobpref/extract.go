package jobpref

import (
	"strings"
	"unicode/utf8"
)

// Prefectures は都道府県。企業検索の地域の絞り込み（repositories.Prefectures）と同じ一覧。
var Prefectures = []string{
	"北海道", "青森県", "岩手県", "宮城県", "秋田県", "山形県", "福島県",
	"茨城県", "栃木県", "群馬県", "埼玉県", "千葉県", "東京都", "神奈川県",
	"新潟県", "富山県", "石川県", "福井県", "山梨県", "長野県", "岐阜県", "静岡県", "愛知県",
	"三重県", "滋賀県", "京都府", "大阪府", "兵庫県", "奈良県", "和歌山県",
	"鳥取県", "島根県", "岡山県", "広島県", "山口県",
	"徳島県", "香川県", "愛媛県", "高知県",
	"福岡県", "佐賀県", "長崎県", "熊本県", "大分県", "宮崎県", "鹿児島県", "沖縄県",
}

// Industries は分野の選択肢。companies.industry の選択肢（company.IndustryOptions）から「その他」を除いたもの。
var Industries = []string{
	"IT・ソフトウェア", "通信", "金融・保険", "製造業", "商社", "小売", "医療・福祉", "教育",
	"建設・不動産", "運輸・物流", "広告・メディア", "コンサルティング", "人材サービス",
	"飲食・宿泊", "エネルギー・インフラ", "公務・団体",
}

// industryKeywords は自由入力の語 → 分野。小文字で照合する。
var industryKeywords = []struct {
	word     string
	industry string
}{
	{"it", "IT・ソフトウェア"}, {"ソフトウェア", "IT・ソフトウェア"}, {"web", "IT・ソフトウェア"}, {"ウェブ", "IT・ソフトウェア"},
	{"saas", "IT・ソフトウェア"}, {"アプリ", "IT・ソフトウェア"}, {"ゲーム", "IT・ソフトウェア"}, {"インターネット", "IT・ソフトウェア"},
	{"システム開発", "IT・ソフトウェア"}, {"情報通信", "IT・ソフトウェア"},
	{"通信", "通信"},
	{"金融", "金融・保険"}, {"銀行", "金融・保険"}, {"証券", "金融・保険"}, {"保険", "金融・保険"}, {"フィンテック", "金融・保険"},
	{"製造", "製造業"}, {"メーカー", "製造業"}, {"ものづくり", "製造業"}, {"自動車", "製造業"},
	{"商社", "商社"},
	{"小売", "小売"}, {"流通", "小売"},
	{"医療", "医療・福祉"}, {"福祉", "医療・福祉"}, {"介護", "医療・福祉"}, {"ヘルスケア", "医療・福祉"},
	{"教育", "教育"},
	{"建設", "建設・不動産"}, {"不動産", "建設・不動産"},
	{"物流", "運輸・物流"}, {"運輸", "運輸・物流"},
	{"広告", "広告・メディア"}, {"メディア", "広告・メディア"}, {"出版", "広告・メディア"},
	{"コンサル", "コンサルティング"},
	{"人材", "人材サービス"},
	{"飲食", "飲食・宿泊"}, {"ホテル", "飲食・宿泊"}, {"宿泊", "飲食・宿泊"},
	{"エネルギー", "エネルギー・インフラ"}, {"電力", "エネルギー・インフラ"},
	{"公務", "公務・団体"}, {"公務員", "公務・団体"},
}

// jobKeywords は自由入力の語 → 職種マスタのコード（job_categories.code）。上から順に、最初に当たったものを使う。
// 具体的な語（小分類）を先に置く。
var jobKeywords = []struct {
	word string
	code string
}{
	// 「Web」「アプリ」だけでは分野の話のことがあるので職種にしない（分野の語として拾う）
	{"バックエンド", "ENG-WEB"}, {"フロントエンド", "ENG-WEB"}, {"webエンジニア", "ENG-WEB"},
	{"データ", "ENG-DATA"}, {"機械学習", "ENG-DATA"},
	{"ソフトウェア", "ENG-SW"}, {"アプリ開発", "ENG-SW"},
	{"エンジニア", "ENG"}, {"プログラ", "ENG"}, {"開発", "ENG"}, {"インフラ", "ENG"},
	{"法人営業", "SALES-B2B"}, {"個人営業", "SALES-B2C"}, {"営業", "SALES"},
	{"デジタルマーケ", "MKT-DIG"}, {"マーケ", "MKT"},
	{"人事", "HR"}, {"採用担当", "HR"},
	{"経理", "FIN-ACC"}, {"財務", "FIN-ACC"},
	{"コンサル", "CONS-BIZ"},
}

var noPreferenceWords = []string{"こだわらない", "こだわりはない", "こだわりない", "特にない", "とくにない", "どこでも", "なんでも", "何でも", "決めていない", "決まっていない", "未定", "わからない", "分からない"}

// IsNoPreference は「こだわらない」に当たる回答か。
func IsNoPreference(text string) bool {
	for _, w := range noPreferenceWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// negationWords は、語の後ろに付くと「それは希望しない」になる語。
var negationWords = []string{"以外", "ではなく", "でなく", "じゃなく", "たくない", "向いていない", "向いてない", "興味がない", "興味はない", "嫌", "避け", "苦手", "除く", "除いて", "不要", "いらない",
	"希望しない", "希望しません", "希望はしない", "希望はない", "希望はありません", "興味がありません", "興味はありません", "興味ありません", "興味ない"}

// clauseEnd は、否定を探す範囲の終わり（句読点・改行）。
const clauseEnd = "。．.、，,！!？?\n "

// negatedAfter は、text[end:] の同じ句の中に否定の語があるか。
func negatedAfter(text string, end int) bool {
	rest := text[end:]
	if i := strings.IndexAny(rest, clauseEnd); i >= 0 {
		rest = rest[:i]
	}
	if utf8.RuneCountInString(rest) > 15 {
		rest = string([]rune(rest)[:15])
	}
	for _, w := range negationWords {
		if strings.Contains(rest, w) {
			return true
		}
	}
	return false
}

// findWord は、text に word が「否定されずに」出てくる最初の位置。無ければ -1。
// reject は、出てきた位置ごとに捨てるかを決める（大学名・名字など）。
func findWord(text, word string, reject func(at, end int) bool) int {
	from := 0
	for {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return -1
		}
		at := from + i
		end := at + len(word)
		if !negatedAfter(text, end) && (reject == nil || !reject(at, end)) {
			return at
		}
		from = end
	}
}

// notPlaceSuffixes は、都道府県の名前（都府県を省いた形）の直後に来ると、地名ではなく大学名・人の名前になる語。
var notPlaceSuffixes = []string{"大学", "大生", "先生", "さん", "くん", "君", "様", "氏"}

// ExtractPrefectures は文中の都道府県を返す（都道府県の一覧の順）。「東京」のように都府県を省いた書き方も拾う。
// 否定された語（「東京以外」）と、大学名・人の名前（「千葉大学」「山口先生」）は拾わない。
func ExtractPrefectures(text string) []string {
	var out []string
	for _, p := range Prefectures {
		if prefectureIndex(text, p, true) >= 0 {
			out = append(out, p)
		}
	}
	return out
}

// PrefectureOf は所在地（自由記述）の都道府県。見つからなければ空。最初に出てくるものを使う。
func PrefectureOf(location string) string {
	best, bestAt := "", -1
	for _, p := range Prefectures {
		if at := prefectureIndex(location, p, false); at >= 0 && (bestAt < 0 || at < bestAt) {
			best, bestAt = p, at
		}
	}
	return best
}

// prefectureIndex は文中で pref（または都府県を省いた形）が最初に出てくる位置。無ければ -1。
// 「東京都」の中の「京都」は京都府と読まない。checkNegation なら否定された語を捨てる（本人の入力）。
func prefectureIndex(text, pref string, checkNegation bool) int {
	stem := pref
	if pref != "北海道" {
		for _, suffix := range []string{"都", "府", "県"} {
			stem = strings.TrimSuffix(stem, suffix)
		}
		if utf8.RuneCountInString(stem) < 2 {
			stem = pref
		}
	}
	reject := func(at, end int) bool {
		if stem == "京都" && strings.HasSuffix(text[:at], "東") {
			return true
		}
		if stem == pref {
			return false
		}
		rest := text[end:]
		if strings.HasPrefix(rest, pref[len(stem):]) {
			return false // 「千葉県」のように都府県まで書いてあれば地名
		}
		for _, suf := range notPlaceSuffixes {
			if strings.HasPrefix(rest, suf) {
				return true
			}
		}
		return false
	}
	if !checkNegation {
		from := 0
		for {
			i := strings.Index(text[from:], stem)
			if i < 0 {
				return -1
			}
			at := from + i
			if !reject(at, at+len(stem)) {
				return at
			}
			from = at + len(stem)
		}
	}
	return findWord(text, stem, reject)
}

// notIndustryPhrases は、分野の語を含むが分野の話ではない言い回し（福利厚生・社内制度など）。抽出の前に取り除く。
var notIndustryPhrases = []string{"社会保険", "健康保険", "保険証", "雇用保険", "人材育成", "人材開発", "社員教育", "教育制度", "教育研修", "研修制度", "通信教育", "通信制"}

// ExtractIndustries は文中の語から分野を返す（重複なし、出てきた語の順）。否定された語は拾わない。
func ExtractIndustries(text string) []string {
	for _, p := range notIndustryPhrases {
		text = strings.ReplaceAll(text, p, "　")
	}
	lower := strings.ToLower(text)
	var out []string
	add := func(v string) {
		for _, o := range out {
			if o == v {
				return
			}
		}
		out = append(out, v)
	}
	for _, ind := range Industries {
		if findWord(text, ind, nil) >= 0 {
			add(ind)
		}
	}
	for _, k := range industryKeywords {
		if containsWord(lower, k.word) {
			add(k.industry)
		}
	}
	return out
}

// containsWord は語を否定されずに含むか。英字の語（it, web, saas）は、英単語の一部に当たらないよう前後が英字でないときだけ当てる。
func containsWord(lower, word string) bool {
	var reject func(at, end int) bool
	if isASCIIWord(word) {
		reject = func(at, end int) bool {
			return (at > 0 && isASCIILetter(lower[at-1])) || (end < len(lower) && isASCIILetter(lower[end]))
		}
	}
	return findWord(lower, word, reject) >= 0
}

func isASCIIWord(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isASCIILetter(s[i]) {
			return false
		}
	}
	return true
}

func isASCIILetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// ExtractJobCode は文中の語から職種マスタのコードを返す。見つからなければ空。
// 当たった語の中で最も具体的なもの（小分類）を返す。系統の違う職種（例: 開発と営業）に当たったら、
// どちらか決められないので空を返す（従来の職種の質問に回す）。
func ExtractJobCode(text string) string {
	lower := strings.ToLower(text)
	best := ""
	for _, k := range jobKeywords {
		if !containsWord(lower, k.word) {
			continue
		}
		switch {
		case best == "":
			best = k.code
		case jobFamily(best) != jobFamily(k.code):
			return ""
		case !strings.Contains(best, "-") && strings.Contains(k.code, "-"):
			best = k.code // 大分類より小分類
		}
	}
	return best
}

// jobFamily は職種コードの系統（ENG-WEB → ENG）。
func jobFamily(code string) string {
	family, _, _ := strings.Cut(code, "-")
	return family
}
