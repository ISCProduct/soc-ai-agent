package aifailover

import (
	"encoding/json"
	"strings"
	"unicode"
)

// MouthCue は VOICEVOX audio_query から作る口の形の時刻表（FE の ai_mouth_cues と同形）。
type MouthCue struct {
	StartMs int    `json:"start_ms"`
	EndMs   int    `json:"end_ms"`
	Shape   string `json:"shape"`
}

// MouthCuesFromAudioQuery は VOICEVOX の audio_query JSON からモーラ長に基づく時刻表を作る。
func MouthCuesFromAudioQuery(queryJSON []byte) ([]MouthCue, error) {
	var q struct {
		SpeedScale    float64 `json:"speedScale"`
		AccentPhrases []struct {
			Moras []struct {
				Text            string  `json:"text"`
				Vowel           string  `json:"vowel"`
				VowelLength     float64 `json:"vowel_length"`
				ConsonantLength float64 `json:"consonant_length"`
			} `json:"moras"`
			PauseMora *struct {
				VowelLength float64 `json:"vowel_length"`
			} `json:"pause_mora"`
		} `json:"accent_phrases"`
	}
	if err := json.Unmarshal(queryJSON, &q); err != nil {
		return nil, err
	}
	speed := q.SpeedScale
	if speed <= 0 {
		speed = 1
	}
	var cues []MouthCue
	t := 0.0
	for _, phrase := range q.AccentPhrases {
		for _, m := range phrase.Moras {
			dur := (m.ConsonantLength + m.VowelLength) / speed
			if dur <= 0 {
				continue
			}
			shape := vowelToShape(m.Vowel, m.Text)
			startMs := int(t * 1000)
			t += dur
			endMs := int(t * 1000)
			if endMs <= startMs {
				endMs = startMs + 1
			}
			cues = append(cues, MouthCue{StartMs: startMs, EndMs: endMs, Shape: shape})
		}
		if phrase.PauseMora != nil {
			t += phrase.PauseMora.VowelLength / speed
		}
	}
	return cues, nil
}

func vowelToShape(vowel, text string) string {
	v := strings.ToLower(strings.TrimSpace(vowel))
	switch v {
	case "a":
		return "a"
	case "i":
		return "i"
	case "u":
		return "u"
	case "e":
		return "e"
	case "o":
		return "o"
	case "n", "cl", "pau":
		return "n"
	}
	for _, r := range text {
		if unicode.In(r, unicode.Katakana) || unicode.In(r, unicode.Hiragana) {
			switch r {
			case 'ア', 'ァ', 'あ', 'か', 'カ', 'さ', 'サ', 'た', 'タ', 'な', 'ナ', 'は', 'ハ', 'ま', 'マ', 'や', 'ヤ', 'ら', 'ラ', 'わ', 'ワ', 'が', 'ガ', 'ざ', 'ザ', 'だ', 'ダ', 'ば', 'バ', 'ぱ', 'パ':
				return "a"
			case 'イ', 'ィ', 'い', 'き', 'キ', 'し', 'シ', 'ち', 'チ', 'に', 'ニ', 'ひ', 'ヒ', 'み', 'ミ', 'り', 'リ', 'ぎ', 'ギ', 'じ', 'ジ', 'び', 'ビ', 'ぴ', 'ピ':
				return "i"
			case 'ウ', 'ゥ', 'う', 'く', 'ク', 'す', 'ス', 'つ', 'ツ', 'ぬ', 'ヌ', 'ふ', 'フ', 'む', 'ム', 'ゆ', 'ユ', 'る', 'ル', 'ぐ', 'グ', 'ず', 'ズ', 'ぶ', 'ブ', 'ぷ', 'プ':
				return "u"
			case 'エ', 'ェ', 'え', 'け', 'ケ', 'せ', 'セ', 'て', 'テ', 'ね', 'ネ', 'へ', 'ヘ', 'め', 'メ', 'れ', 'レ', 'げ', 'ゲ', 'ぜ', 'ゼ', 'で', 'デ', 'べ', 'ベ', 'ぺ', 'ペ':
				return "e"
			case 'オ', 'ォ', 'お', 'こ', 'コ', 'そ', 'ソ', 'と', 'ト', 'の', 'ノ', 'ほ', 'ホ', 'も', 'モ', 'よ', 'ヨ', 'ろ', 'ロ', 'を', 'ヲ', 'ご', 'ゴ', 'ぞ', 'ゾ', 'ど', 'ド', 'ぼ', 'ボ', 'ぽ', 'ポ':
				return "o"
			case 'ン', 'ん', 'ッ', 'っ':
				return "n"
			}
		}
	}
	return "n"
}
