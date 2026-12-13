package chat

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// 確認（「合っていますか？」）への答えの判定。言い回しを1つずつ足さず、次の規則と表で決める（LLM は使わない）。
//
//  1. 正規化: NFKC（全角英数・半角カナ）→ 小文字 → カタカナをひらがな → 主な漢字をひらがな（合って→あって、違→ちが）。
//  2. 番号: 「1」は肯定、「2」は否定。「1: 理由」の理由が番号と逆なら不明瞭。
//  3. 句読点・記号・空白・逆接（けど）で節に分け、節ごとに次の順で判定する。
//     a. 否定語が肯定を作る定型（違いはない・問題ない・間違いない・相違ない）を肯定の印に置き換える
//     b. 迷い（わからない・たぶん・〜かも・どっちでも・うーん）があれば不明瞭
//     c. 否定・訂正（いいえ・いや・違う・直す・変えたい・問題・〜ない・〜ません・じゃない）があれば否定
//     d. 肯定（はい・うん・そう・合って・大丈夫・OK・お願いします・肯定の印）があれば肯定
//  4. 節をまとめる: 否定が1つでもあれば否定（「はい、違います」「問題ないけど直したい」）、次に不明瞭、次に肯定。どれも無ければ不明瞭。

type confirmResult int

const (
	confirmUnclear confirmResult = iota
	confirmYes
	confirmNo
)

// confirmKanji は判定に使う漢字をひらがなにそろえる（長い語を先に置く）。
var confirmKanji = strings.NewReplacer(
	"間違", "まちが", "相違", "ちがい", "違", "ちが", "正直", "しょうじき", "直", "なお", "合", "あ",
	"大丈夫", "だいじょうぶ", "問題", "もんだい", "正し", "ただし", "変更", "へんこう", "変え", "かえ",
	"修正", "しゅうせい", "訂正", "ていせい", "了解", "りょうかい", "承知", "しょうち", "願", "ねが",
	"分か", "わか", "判ら", "わから", "解ら", "わから", "知ら", "しら", "多分", "たぶん", "通り", "とおり",
	"無い", "ない", "無く", "なく", "無し", "なし", "特に", "とくに", "別に", "べつに", "嫌", "いや", "駄目", "だめ",
	"良い", "よい", "良く", "よく", "結構", "けっこう", "思", "おも", "気が", "きが", "迷", "まよ",
	"すみません", "", "すいません", "", // 前置きの「ません」を否定と読まない
)

// confirmPositiveIdiom は否定語が肯定を作る定型。「問題なのは」「間違いがあります」は当たらない（〜ない・〜なく・〜なし・〜ありません まで見る）。
var confirmPositiveIdiom = regexp.MustCompile(`(ちがい|もんだい)(は|が|も)?(とくに|べつに|まったく|ぜんぜん|なにも|いっさい)?(ない|なく|なし|ありません|ございません)`)

const confirmPositiveMark = "\uE000" // 肯定の定型を置き換える印（私用領域の文字。入力には現れない）

var (
	confirmUnsure   = []string{"わから", "わかりません", "わかん", "しらな", "しりません", "どっちでも", "どちらでも", "うーん", "うーむ", "んー", "えーと", "ええと", "えっと", "たぶん", "おそらく", "かもしれ", "きがする", "まよ", "びみょう"}
	confirmNoStart  = []string{"いいえ", "いえ", "いや", "ううん", "no", "ng"}
	confirmNoWords  = []string{"ちが", "なお", "かえた", "かえて", "かえる", "かえま", "へんこう", "しゅうせい", "ていせい", "もんだい", "だめ"}
	confirmNegForms = []string{"ない", "なく", "なかった", "ません", "じゃな", "ではな"}
	confirmYesStart = []string{"はい", "はーい", "うん", "ええ", "そう", "ok", "おっけ", "おけ", "おーけー", "りょうかい", "しょうち", "いいよ"}
	confirmYesWords = []string{confirmPositiveMark, "あってい", "あってる", "あってま", "あってお", "だいじょうぶ", "そのとおり", "おねがい", "ただしい", "でいい", "でよい", "でok", "わかりました"}
)

// confirmAnswer は確認への答えを肯定・否定・不明瞭に分ける。
func confirmAnswer(answer string) confirmResult {
	a := normalizeConfirm(answer)
	if n := choiceNumber(a); n == 1 || n == 2 {
		want := map[int]confirmResult{1: confirmYes, 2: confirmNo}[n]
		if _, reason, ok := strings.Cut(a, ":"); ok {
			if r := confirmText(reason); r != confirmUnclear && r != want {
				return confirmUnclear // 番号と理由が逆（「1: 違います」）
			}
		}
		return want
	}
	return confirmText(a)
}

// confirmNegated は、否定・訂正の語を含むか（2回読み取れなかった職種の確認で、職種から聞き直すかに使う）。
// 「〜ない」だけでは否定にしない（「わからない」で職種を消さない）。
func confirmNegated(answer string) bool {
	for _, c := range confirmClauses(normalizeConfirm(answer)) {
		if hasPrefixAny(c, confirmNoStart) || containsAny(c, confirmNoWords) || containsAny(c, []string{"じゃな", "ではな", "くない"}) {
			return true
		}
	}
	return false
}

func confirmText(s string) confirmResult {
	var yes, unsure bool
	for _, c := range confirmClauses(s) {
		switch {
		case containsAny(c, confirmUnsure) || strings.HasSuffix(c, "かも") || strings.HasSuffix(c, "かな"):
			unsure = true
		case hasPrefixAny(c, confirmNoStart) || containsAny(c, confirmNoWords) || containsAny(c, confirmNegForms):
			return confirmNo
		case hasPrefixAny(c, confirmYesStart) || containsAny(c, confirmYesWords):
			yes = true
		}
	}
	switch {
	case unsure:
		return confirmUnclear
	case yes:
		return confirmYes
	}
	return confirmUnclear
}

// confirmClauses は句読点・記号・空白・逆接（けど）で分け、肯定の定型を印に置き換えた節。
func confirmClauses(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}) {
		for _, c := range strings.Split(strings.ReplaceAll(f, "けれど", "けど"), "けど") {
			if c != "" {
				out = append(out, confirmPositiveIdiom.ReplaceAllString(c, confirmPositiveMark))
			}
		}
	}
	return out
}

func normalizeConfirm(s string) string {
	s = strings.ToLower(norm.NFKC.String(strings.TrimSpace(s)))
	s = strings.Map(func(r rune) rune {
		if r >= 'ァ' && r <= 'ヶ' {
			return r - 0x60 // カタカナ → ひらがな
		}
		return r
	}, s)
	return confirmKanji.Replace(s)
}

func hasPrefixAny(s string, words []string) bool {
	for _, w := range words {
		if strings.HasPrefix(s, w) {
			return true
		}
	}
	return false
}
