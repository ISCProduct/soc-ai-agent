package chat

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// 確認（「合っていますか？」）への答えの判定。言い回しを1つずつ足さず、次の規則と表で決める（LLM は使わない）。
// 方針: はっきり肯定のときだけ肯定、はっきり否定・訂正のときだけ否定、それ以外は不明瞭（聞き直し）に倒す。
// 誤って肯定にすると未確認の値で推薦が並び、誤って否定にすると職種が消えて聞き直しになるため。
//
//  1. 正規化: NFKC（全角英数・半角カナ）→ 小文字 → カタカナをひらがな → 主な漢字をひらがな（合って→あって、違→ちが）。
//  2. 番号: 「1」は肯定、「2」は否定。「1: 理由」の理由が番号と逆なら不明瞭。
//  3. 句読点・記号で節に分け、節の中の空白は詰める。逆接は「けど」「ますが・ですが・ませんが」の位置でも分ける
//     （「が」は名詞の「が」と区別できないので丁寧形のあとだけ。文頭の「ただ・でも・しかし」は分けなくても残りが別の節になる）。
//  4. 節ごとに次の順で判定する。
//     a. 否定語が肯定を作る定型を肯定の印に置き換える（confirmPositiveIdiom）
//        - 問題・変更を表す名詞 +(は|が|も)? + 副詞? + ない/なし/ありません（問題ない・異議ありません・変更はありません）
//        - 直さなくていい・直す必要はない・直したくない・そのままでいい・構わない・間違っていない
//     b. 迷い（わからない・たぶん・〜かも・どっちでも・うーん）があれば不明瞭
//     c. 否定・訂正（いいえ・いや・違う・直す・変えたい・問題・〜ない・〜ません・じゃない）があれば否定
//     d. 肯定（はい・うん・そう・合って・大丈夫・OK・お願いします・肯定の印）があれば肯定
//        「大阪でお願いします」のように「〜で」で値を言い直したものは肯定にしない（それで・そのままで は a で肯定）
//     e. どれにも当たらない内容（「勤務地は大阪にしたいです」）は、その他
//  5. 節をまとめる: 否定が1つでもあれば否定、次に迷いがあれば不明瞭。肯定の節だけなら肯定、その他の節が混じれば不明瞭。
//  短い語（はい・うん・そう・いや・おけ・no など）は、節の全体か「です・ね・よ」で終わるときだけ当てる（「はいる」「いやし」に当てない）。

type confirmResult int

const (
	confirmUnclear confirmResult = iota
	confirmYes
	confirmNo
)

// confirmKanji は判定に使う漢字をひらがなにそろえる（長い語を先に置く）。
var confirmKanji = strings.NewReplacer(
	"間違", "まちが", "相違", "そうい", "違", "ちが", "直す", "なおす", "直し", "なおし", "直さ", "なおさ", "合", "あ", // 「素直」「直接」は置き換えない
	"全く", "まったく", "全然", "ぜんぜん", "一切", "いっさい", "何も", "なにも", "必要", "ひつよう", "言う", "いう",
	"異議", "いぎ", "異論", "いろん", "異存", "いぞん", "文句", "もんく", "不満", "ふまん", "申し分", "もうしぶん", "構", "かま",
	"大丈夫", "だいじょうぶ", "問題", "もんだい", "正し", "ただし", "変更", "へんこう", "変え", "かえ",
	"修正", "しゅうせい", "訂正", "ていせい", "了解", "りょうかい", "承知", "しょうち", "願", "ねが",
	"分か", "わか", "判ら", "わから", "解ら", "わから", "知ら", "しら", "多分", "たぶん", "通り", "とおり",
	"無い", "ない", "無く", "なく", "無し", "なし", "特に", "とくに", "別に", "べつに", "嫌", "いや", "駄目", "だめ",
	"良い", "よい", "良く", "よく", "結構", "けっこう", "思", "おも", "気が", "きが", "迷", "まよ",
	"すみません", "", "すいません", "", // 前置きの「ません」を否定と読まない
)

// confirmPositiveIdiom は否定語が肯定を作る定型。「問題なのは」「間違いがあります」は当たらない（〜ない・〜なく・〜なし・〜ありません まで見る）。
var confirmPositiveIdiom = regexp.MustCompile(
	// 問題・変更を表す名詞 + (は|が|も)? + 副詞? + 否定
	`(?:(?:もんだい|ちがい|まちがい|そうい|へんこう|しゅうせい|ていせい|いぎ|いろん|いぞん|もんく|ふまん|もうしぶん|いうこと|なおすところ|` +
		`(?:なおす|かえる|しゅうせいする|へんこうする|ていせいする|しゅうせいの|へんこうの|ていせいの)ひつよう)` +
		`(?:は|が|も)?(?:とくに|べつに|まったく|ぜんぜん|なにも|いっさい)?(?:ない|なく|なし|ありません|ございません)` +
		// 直さなくていい・構わない・直したくない・そのままでいい・間違っていない
		`|(?:なおさ|かえ|しゅうせいし|へんこうし|ていせいし)なくて(?:も)?(?:いい|よい|だいじょうぶ|かま(?:いません|わない|わん)|ok)` +
		`|(?:なおし|かえ|しゅうせいし|へんこうし|ていせいし)たくない` +
		`|(?:それ|これ|そちら|こちら|そのまま|このまま)で?(?:いい|よい|だいじょうぶ|おねがい|かま(?:いません|わない|わん)|ok)` +
		`|かま(?:いません|わない|わん)` +
		`|まちがって(?:い|お)?(?:ない|ません))`)

const confirmPositiveMark = "\uE000" // 肯定の定型を置き換える印（私用領域の文字。入力には現れない）

var (
	confirmUnsure      = []string{"わから", "わかりません", "わかん", "しらな", "しりません", "どっちでも", "どちらでも", "うーん", "うーむ", "んー", "えーと", "ええと", "えっと", "たぶん", "おそらく", "かもしれ", "きがする", "まよ", "びみょう"}
	confirmNoShort     = []string{"いや", "いえ", "no", "nope", "ng"} // 節の全体か語尾つきのときだけ
	confirmNoStart     = []string{"いいえ", "ううん"}
	confirmNoWords     = []string{"ちが", "なお", "かえた", "かえて", "かえる", "かえま", "へんこう", "しゅうせい", "ていせい", "もんだい", "だめ"}
	confirmNegForms    = []string{"ない", "なく", "なかった", "ません", "じゃな", "ではな"}
	confirmYesShort    = []string{"はい", "うん", "ええ", "そう", "おけ", "ok", "okay", "yes", "yeah", "いい", "よい", "いいとおもいます", "よいとおもいます"}
	confirmYesStart    = []string{"はーい", "おっけ", "おーけー", "りょうかい", "しょうち", "いいよ"}
	confirmYesWords    = []string{confirmPositiveMark, "あってい", "あってる", "あってま", "あってお", "だいじょうぶ", "そのとおり", "おねがい", "ただしい", "わかりました"}
	confirmEndings     = []string{"ですね", "ですよ", "です", "よ", "ね"}          // 短い語のあとに付いてよい語尾。これだけの節は数えない
	confirmValueWith   = regexp.MustCompile(`で(?:いい|よい|だいじょうぶ|おねがい|ok)`) // 「大阪でお願いします」: 値の言い直し
	confirmAdversative = strings.NewReplacer("けれども", "けど\x00", "けれど", "けど\x00", "けど", "\x00", "ますが", "ます\x00", "ですが", "です\x00", "ませんが", "ません\x00")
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
		if confirmClauseNo(c) || containsAny(c, []string{"じゃな", "ではな", "くない"}) {
			return true
		}
	}
	return false
}

// confirmClauseNo は、否定・訂正の言葉で始まるか含むか（〜ない・〜ません の語尾は見ない）。
func confirmClauseNo(c string) bool {
	return confirmShort(c, confirmNoShort) || hasPrefixAny(c, confirmNoStart) || containsAny(c, confirmNoWords)
}

// confirmShort は、節が短い語そのものか、短い語 + 語尾（です・ね・よ）か。
func confirmShort(c string, words []string) bool {
	return slices.Contains(words, c) || slices.Contains(words, trimConfirmEnding(c))
}

func trimConfirmEnding(c string) string {
	for _, e := range confirmEndings {
		if t, ok := strings.CutSuffix(c, e); ok {
			return t
		}
	}
	return c
}

func confirmText(s string) confirmResult {
	var yes, unsure, other bool
	for _, c := range confirmClauses(s) {
		if trimConfirmEnding(c) == "" {
			continue // 「Ok です」の「です」
		}
		switch {
		case containsAny(c, confirmUnsure) || strings.HasSuffix(c, "かも") || strings.HasSuffix(c, "かな"):
			unsure = true
		case confirmClauseNo(c) || containsAny(c, confirmNegForms):
			return confirmNo
		case confirmValueWith.MatchString(c):
			other = true // 「大阪でお願いします」は値の言い直し
		case confirmShort(c, confirmYesShort) || hasPrefixAny(c, confirmYesStart) || containsAny(c, confirmYesWords):
			yes = true
		default:
			other = true
		}
	}
	if yes && !unsure && !other {
		return confirmYes
	}
	return confirmUnclear
}

// confirmClauses は句読点・記号と逆接で分け、空白を詰め、肯定の定型を印に置き換えた節。
func confirmClauses(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r)
	}) {
		f = strings.Join(strings.Fields(f), "")
		for _, c := range strings.Split(confirmAdversative.Replace(f), "\x00") {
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
