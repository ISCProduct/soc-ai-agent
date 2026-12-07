/**
 * 応答文の読みと音声波形から、3D面接官の口の形の時刻表を作る（SOCAIAGENT-749）。
 * 描画には依存しない純粋関数。形名は API の a|i|u|e|o|n と、モーフ aa/ih/ou/ee/oh の両方を扱う。
 */

export type MouthShape = 'a' | 'i' | 'u' | 'e' | 'o' | 'n'

export type ReadingPhrase = {
  kana: string
  pause: boolean
}

export type MouthCue = {
  /** 開始（秒） */
  start: number
  /** 終了（秒） */
  end: number
  /** null は開け閉めのみ（英字区間など） */
  shape: MouthShape | null
  /** 無声化などで弱めるときの重み（0-1） */
  weight: number
}

export type MouthCueFrame = {
  shape: MouthShape | null
  /** 形の強さ 0-1（開き具合は別途 level で掛ける） */
  weight: number
}

/** VRM 標準の表情名への対応 */
export const SHAPE_TO_MORPH: Record<MouthShape, string | null> = {
  a: 'aa',
  i: 'ih',
  u: 'ou',
  e: 'ee',
  o: 'oh',
  n: null, // 閉じる
}

const SMALL_YA = new Set(['ャ', 'ュ', 'ョ', 'ャ'.normalize(), 'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'ゃ', 'ゅ', 'ょ'])
const VOWEL_MAP: Record<string, MouthShape> = {
  ア: 'a', カ: 'a', サ: 'a', タ: 'a', ナ: 'a', ハ: 'a', マ: 'a', ヤ: 'a', ラ: 'a', ワ: 'a', ガ: 'a', ザ: 'a', ダ: 'a', バ: 'a', パ: 'a',
  イ: 'i', キ: 'i', シ: 'i', チ: 'i', ニ: 'i', ヒ: 'i', ミ: 'i', リ: 'i', ギ: 'i', ジ: 'i', ヂ: 'i', ビ: 'i', ピ: 'i', ィ: 'i',
  ウ: 'u', ク: 'u', ス: 'u', ツ: 'u', ヌ: 'u', フ: 'u', ム: 'u', ユ: 'u', ル: 'u', グ: 'u', ズ: 'u', ヅ: 'u', ブ: 'u', プ: 'u', ヴ: 'u', ゥ: 'u',
  エ: 'e', ケ: 'e', セ: 'e', テ: 'e', ネ: 'e', ヘ: 'e', メ: 'e', レ: 'e', ゲ: 'e', ゼ: 'e', デ: 'e', ベ: 'e', ペ: 'e', ェ: 'e',
  オ: 'o', コ: 'o', ソ: 'o', ト: 'o', ノ: 'o', ホ: 'o', モ: 'o', ヨ: 'o', ロ: 'o', ヲ: 'o', ゴ: 'o', ゾ: 'o', ド: 'o', ボ: 'o', ポ: 'o', ォ: 'o',
  ン: 'n', ッ: 'n',
}

/** 無声化しやすい行 */
const DEVOICEABLE = new Set(['シ', 'ス', 'キ', 'ク', 'チ', 'ツ', 'ヒ', 'フ'])

const VOICELESS_CONSONANT_NEXT = /[キクケコカサシスセソタチツテトハヒフヘホパピプペポ]/

export type Mora = {
  text: string
  shape: MouthShape | null
  /** 開け閉めのみ（？を含む） */
  amplitudeOnly: boolean
  weight: number
}

/** カタカナ読みをモーラ列に分解し、口の形を付ける */
export function kanaToMoras(kana: string): Mora[] {
  const chars = Array.from(kana.normalize('NFKC'))
  const moras: Mora[] = []
  for (let i = 0; i < chars.length; i++) {
    const c = chars[i]
    if (c === 'ー' || c === 'ｰ') {
      if (moras.length > 0) {
        moras.push({ ...moras[moras.length - 1], text: c })
      }
      continue
    }
    if (c === '？' || c === '?') {
      moras.push({ text: c, shape: null, amplitudeOnly: true, weight: 1 })
      continue
    }
    const next = chars[i + 1]
    let text = c
    let youon: MouthShape | null = null
    if (next === 'ャ' || next === 'ゃ') {
      text = c + next
      youon = 'a'
      i++
    } else if (next === 'ュ' || next === 'ゅ') {
      text = c + next
      youon = 'u'
      i++
    } else if (next === 'ョ' || next === 'ょ') {
      text = c + next
      youon = 'o'
      i++
    } else if (next && SMALL_YA.has(next)) {
      text = c + next
      i++
    }
    const base = text[0]
    const shape = youon ?? VOWEL_MAP[base] ?? VOWEL_MAP[text] ?? null
    moras.push({
      text,
      shape: shape ?? (base === 'ン' || base === 'ッ' ? 'n' : 'a'),
      amplitudeOnly: false,
      weight: 1,
    })
  }

  // 無声化: 無声子音の前と文末で弱める
  for (let i = 0; i < moras.length; i++) {
    const m = moras[i]
    if (!DEVOICEABLE.has(m.text[0])) continue
    const next = moras[i + 1]
    const atEnd = i === moras.length - 1
    const beforeVoiceless = next && VOICELESS_CONSONANT_NEXT.test(next.text[0])
    if (atEnd || beforeVoiceless) {
      moras[i] = { ...m, weight: 0.3 }
    }
  }
  return moras
}

export type VoiceSegment = { start: number; end: number }

/**
 * 波形（-1..1 のサンプル）から声の区間を検出する。
 * 10ms ごとの RMS が閾値（最大の 10%）を下回る時間が 150ms 以上続く所で区切る。
 */
export function detectVoiceSegments(
  samples: Float32Array,
  sampleRate: number,
  opts?: { frameMs?: number; silenceMs?: number; thresholdRatio?: number },
): VoiceSegment[] {
  const frameMs = opts?.frameMs ?? 10
  const silenceMs = opts?.silenceMs ?? 150
  const thresholdRatio = opts?.thresholdRatio ?? 0.1
  if (samples.length === 0 || sampleRate <= 0) return []

  const frameSize = Math.max(1, Math.round(sampleRate * (frameMs / 1000)))
  const rmsList: number[] = []
  for (let i = 0; i < samples.length; i += frameSize) {
    const end = Math.min(samples.length, i + frameSize)
    let sum = 0
    for (let j = i; j < end; j++) sum += samples[j] * samples[j]
    rmsList.push(Math.sqrt(sum / (end - i)))
  }
  const peak = Math.max(...rmsList, 0)
  const threshold = peak * thresholdRatio
  const silenceFrames = Math.max(1, Math.round(silenceMs / frameMs))

  const segments: VoiceSegment[] = []
  let segStart: number | null = null
  let silentCount = 0

  for (let i = 0; i < rmsList.length; i++) {
    const t = (i * frameSize) / sampleRate
    const voiced = rmsList[i] >= threshold && peak > 0
    if (voiced) {
      if (segStart === null) segStart = t
      silentCount = 0
      continue
    }
    if (segStart === null) continue
    silentCount++
    if (silentCount >= silenceFrames) {
      const end = ((i - silentCount + 1) * frameSize) / sampleRate
      if (end > segStart) segments.push({ start: segStart, end })
      segStart = null
      silentCount = 0
    }
  }
  if (segStart !== null) {
    segments.push({ start: segStart, end: samples.length / sampleRate })
  }
  return segments
}

/** 読みの句を pause:true ごとにまとめる */
export function groupPhrases(phrases: ReadingPhrase[]): ReadingPhrase[][] {
  const groups: ReadingPhrase[][] = []
  let cur: ReadingPhrase[] = []
  for (const p of phrases) {
    cur.push(p)
    if (p.pause) {
      groups.push(cur)
      cur = []
    }
  }
  if (cur.length > 0) groups.push(cur)
  return groups
}

/**
 * 読みの区切りと声の区間を対応させ、モーラを均等に並べた時刻表を作る。
 * 数が合わないときは短い無音から順につなぐ。それでも合わなければ全体を1区間にする。
 */
export function buildMouthCues(
  phrases: ReadingPhrase[],
  segments: VoiceSegment[],
): MouthCue[] {
  if (phrases.length === 0) return []

  const groups = groupPhrases(phrases)
  let segs = segments.slice()
  if (segs.length === 0) {
    // 区間が取れないときは 0..仮の長さ。呼び出し側で音声長に合わせるのが望ましいが、
    // ここではモーラ数×80ms の仮区間を1つ置く。
    const moraCount = groups.reduce((n, g) => n + g.reduce((m, p) => m + kanaToMoras(p.kana).length, 0), 0)
    segs = [{ start: 0, end: Math.max(0.2, moraCount * 0.08) }]
  }

  if (segs.length > groups.length) {
    segs = mergeShortestGaps(segs, groups.length)
  }
  if (segs.length < groups.length) {
    // グループを前から区間に割り当て、余った句は最後の区間へ
    return assignGroupsToSegments(groups, segs)
  }
  return assignGroupsToSegments(groups, segs)
}

function mergeShortestGaps(segs: VoiceSegment[], target: number): VoiceSegment[] {
  const out = segs.map((s) => ({ ...s }))
  while (out.length > target) {
    let best = 0
    let bestGap = Infinity
    for (let i = 0; i < out.length - 1; i++) {
      const gap = out[i + 1].start - out[i].end
      if (gap < bestGap) {
        bestGap = gap
        best = i
      }
    }
    out[best] = { start: out[best].start, end: out[best + 1].end }
    out.splice(best + 1, 1)
  }
  return out
}

function assignGroupsToSegments(groups: ReadingPhrase[][], segs: VoiceSegment[]): MouthCue[] {
  const cues: MouthCue[] = []
  const n = Math.min(groups.length, segs.length)
  for (let i = 0; i < n; i++) {
    // 区間が句より少ないとき、余りは最後の区間へまとめる
    const phrases = i === n - 1 ? groups.slice(i).flat() : groups[i]
    cues.push(...cuesForPhrasesInSegment(phrases, segs[i]))
  }
  return cues
}

function cuesForPhrasesInSegment(phrases: ReadingPhrase[], seg: VoiceSegment): MouthCue[] {
  const amplitudeOnly = phrases.some((p) => p.kana.includes('？') || p.kana.includes('?'))
  const moras = phrases.flatMap((p) => kanaToMoras(p.kana))
  if (moras.length === 0) return []
  const dur = Math.max(0.01, seg.end - seg.start)
  const slot = dur / moras.length
  return moras.map((m, i) => ({
    start: seg.start + i * slot,
    end: seg.start + (i + 1) * slot,
    shape: amplitudeOnly || m.amplitudeOnly ? null : m.shape,
    weight: m.weight,
  }))
}

/** 時刻表と BE から来た正確な cues（ms）を MouthCue[] に正規化する */
export function normalizeServerMouthCues(
  cues: Array<{ start_ms: number; end_ms: number; shape: string }>,
): MouthCue[] {
  return cues.map((c) => ({
    start: c.start_ms / 1000,
    end: c.end_ms / 1000,
    shape: parseShape(c.shape),
    weight: 1,
  }))
}

function parseShape(s: string): MouthShape | null {
  const v = s.toLowerCase()
  if (v === 'a' || v === 'i' || v === 'u' || v === 'e' || v === 'o' || v === 'n') return v
  return null
}

const BLEND_MS = 0.06

/**
 * 再生時刻 t（秒）の口の形。切り替えは 60ms でつなぐ。
 * 形が無い区間は shape:null（開け閉めのみ）。
 */
export function cueAt(cues: readonly MouthCue[], t: number): MouthCueFrame {
  if (cues.length === 0) return { shape: null, weight: 1 }
  let current: MouthCue | null = null
  let prev: MouthCue | null = null
  for (const c of cues) {
    if (t >= c.start && t < c.end) {
      current = c
      break
    }
    if (t >= c.end) prev = c
  }
  if (!current) {
    if (t < cues[0].start) return { shape: null, weight: 0 }
    return { shape: null, weight: 0 }
  }
  const into = t - current.start
  if (into < BLEND_MS && prev && prev.shape && current.shape && prev.shape !== current.shape) {
    const w = into / BLEND_MS
    return { shape: current.shape, weight: current.weight * w + prev.weight * (1 - w) }
  }
  return { shape: current.shape, weight: current.weight }
}

/**
 * 読みと（任意の）サーバー cues・音声サンプルから最終の時刻表を作る。
 * サーバー cues があればそれを優先する。
 */
export function resolveMouthCues(args: {
  reading?: ReadingPhrase[] | null
  serverCues?: Array<{ start_ms: number; end_ms: number; shape: string }> | null
  samples?: Float32Array | null
  sampleRate?: number
}): MouthCue[] {
  if (args.serverCues && args.serverCues.length > 0) {
    return normalizeServerMouthCues(args.serverCues)
  }
  const reading = args.reading ?? []
  if (reading.length === 0) return []
  const segments =
    args.samples && args.sampleRate
      ? detectVoiceSegments(args.samples, args.sampleRate)
      : []
  return buildMouthCues(reading, segments)
}
