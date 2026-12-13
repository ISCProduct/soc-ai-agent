export type ChatChoiceOption = {
  value: string
  label: string
  text: string
}

function normalizeChoiceKey(s: string): string {
  return s
    .trim()
    .toLowerCase()
    .replace(/[\s　、。・（）()：:．.／/]/g, '')
}

function isOtherChoice(text: string): boolean {
  return text.includes('その他')
}

// 選択肢の語を含んでいても、その選択肢を選んだとは言えない言い回し（「〜以外」「〜ではなく」など）。
// 「ない」単独にすると理由の文（「人に頼らないので」）まで否定扱いになるので、否定の形に絞る
const NEGATION_WORDS = ['ではない', 'じゃない', 'ではなく', 'じゃなく', '以外', 'たくない', '希望しない', '嫌', '苦手', '除']

function choiceTextsMatch(answer: string, option: string): boolean {
  const a = normalizeChoiceKey(answer)
  const o = normalizeChoiceKey(option)
  if (!a || !o) return false
  if (a === o) return true
  if ([...a].length >= 4 && [...o].length >= 4) {
    if (a.includes(o)) {
      return !NEGATION_WORDS.some((w) => a.replace(o, '').includes(w))
    }
    return o.includes(a)
  }
  return false
}

/**
 * 選択肢表示中の自由入力を、可能な限り選択肢記号へ正規化する。
 * 「その他」活性時やラベル不一致の自由記述はそのまま返す。
 */
export function resolveChatOutgoingMessage(
  input: string,
  choices: ChatChoiceOption[],
  otherChoiceActive: boolean,
): string {
  const trimmed = input.trim()
  if (!trimmed) return trimmed
  if (choices.length === 0 || otherChoiceActive) return trimmed

  const upper = trimmed.toUpperCase()
  if (/^[A-E]$/.test(upper)) return upper
  if (/^[1-5]$/.test(trimmed)) return trimmed

  const candidates = choices.filter((c) => !isOtherChoice(c.text))
  // 全文と一致する選択肢を優先する（「データ分析」と「データ分析・可視化」）
  const key = normalizeChoiceKey(trimmed)
  const exact = candidates.filter((c) => normalizeChoiceKey(c.text) === key)
  if (exact.length === 1) return exact[0].value

  // 複数の選択肢に当たる文章（「AとB」）は、どれか1つにせず原文のまま送る
  const matched = candidates.filter((c) => choiceTextsMatch(trimmed, c.text))
  return matched.length === 1 ? matched[0].value : trimmed
}

/**
 * 選択中の記号と任意理由テキストから送信メッセージを組み立てる。
 * 理由あり: "A: 理由" / 理由なし: "A"
 */
export function buildChoiceOutgoingMessage(selectedValue: string, reason: string): string {
  const letter = selectedValue.trim()
  const trimmedReason = reason.trim()
  if (!letter) return trimmedReason
  if (!trimmedReason) return letter
  return `${letter}: ${trimmedReason}`
}
