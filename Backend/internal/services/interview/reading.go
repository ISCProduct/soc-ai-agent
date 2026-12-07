package interview

import (
	"strings"
	"sync"
	"unicode"

	"github.com/ikawaha/kagome-dict/ipa"
	"github.com/ikawaha/kagome/v2/tokenizer"
)

// ReadingPhrase は応答文を句読点で区切った読み（カタカナ）。
// pause はその句の後ろに句読点があることを示す（DesignDoc SOCAIAGENT-749）。
type ReadingPhrase struct {
	Kana  string `json:"kana"`
	Pause bool   `json:"pause"`
}

// MouthCue は VOICEVOX 経路などで返す正確な口の形の時刻表。
// shape は a|i|u|e|o|n。
type MouthCue struct {
	StartMs int    `json:"start_ms"`
	EndMs   int    `json:"end_ms"`
	Shape   string `json:"shape"`
}

var (
	readingTokOnce sync.Once
	readingTok     *tokenizer.Tokenizer
	readingTokErr  error
)

func readingTokenizer() (*tokenizer.Tokenizer, error) {
	readingTokOnce.Do(func() {
		readingTok, readingTokErr = tokenizer.New(ipa.Dict(), tokenizer.OmitBosEos())
	})
	return readingTok, readingTokErr
}

// BuildAIReading は面接官の応答文から読み（カタカナ）の句配列を作る。
// 読めない語（英字など）は「？」に置き換える。空文字は空配列。
func BuildAIReading(text string) []ReadingPhrase {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	tok, err := readingTokenizer()
	if err != nil || tok == nil {
		return fallbackReading(text)
	}

	var phrases []ReadingPhrase
	var buf strings.Builder
	flush := func(pause bool) {
		kana := strings.TrimSpace(buf.String())
		buf.Reset()
		if kana == "" && !pause {
			return
		}
		if kana == "" {
			kana = "？"
		}
		phrases = append(phrases, ReadingPhrase{Kana: kana, Pause: pause})
	}

	tokens := tok.Analyze(text, tokenizer.Normal)
	for _, t := range tokens {
		surface := t.Surface
		if surface == "" {
			continue
		}
		if isReadingPause(surface) {
			flush(true)
			continue
		}
		reading := tokenReading(t)
		if reading == "" {
			buf.WriteString("？")
			continue
		}
		buf.WriteString(reading)
	}
	flush(false)
	return phrases
}

func tokenReading(t tokenizer.Token) string {
	// IPA: 0品詞 … 6原形 7読み 8発音
	features := t.Features()
	if len(features) > 7 {
		r := features[7]
		if r != "" && r != "*" {
			return toKatakana(r)
		}
	}
	if len(features) > 8 {
		r := features[8]
		if r != "" && r != "*" {
			return toKatakana(r)
		}
	}
	// カタカナ・ひらがなはそのまま（記号は落とす）
	var b strings.Builder
	unknown := false
	for _, r := range t.Surface {
		switch {
		case isHiragana(r):
			b.WriteRune(r + 0x60) // ひらがな→カタカナ
		case isKatakana(r):
			b.WriteRune(r)
		case unicode.Is(unicode.Han, r):
			unknown = true
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			unknown = true
		}
	}
	if unknown || b.Len() == 0 {
		return ""
	}
	return b.String()
}

func isReadingPause(s string) bool {
	switch s {
	case "。", "、", "！", "？", "!", "?", "．", "，", "\n":
		return true
	default:
		return false
	}
}

func isHiragana(r rune) bool { return r >= 'ぁ' && r <= 'ゖ' }
func isKatakana(r rune) bool { return r >= 'ァ' && r <= 'ヺ' }

func toKatakana(s string) string {
	var b strings.Builder
	for _, r := range s {
		if isHiragana(r) {
			b.WriteRune(r + 0x60)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// tokenizer が使えないときの最低限の分割（句読点だけ）。
func fallbackReading(text string) []ReadingPhrase {
	var phrases []ReadingPhrase
	var buf strings.Builder
	flush := func(pause bool) {
		kana := strings.TrimSpace(buf.String())
		buf.Reset()
		if kana == "" && !pause {
			return
		}
		if kana == "" {
			kana = "？"
		}
		phrases = append(phrases, ReadingPhrase{Kana: kana, Pause: pause})
	}
	for _, r := range text {
		if isReadingPause(string(r)) {
			flush(true)
			continue
		}
		if unicode.IsLetter(r) && r < 0x80 {
			buf.WriteString("？")
			continue
		}
		if isHiragana(r) {
			buf.WriteRune(r + 0x60)
			continue
		}
		if isKatakana(r) || unicode.Is(unicode.Han, r) {
			buf.WriteRune(r)
			continue
		}
		if unicode.IsDigit(r) {
			buf.WriteString("？")
		}
	}
	flush(false)
	return phrases
}
