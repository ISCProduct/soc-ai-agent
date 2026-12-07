import {
  buildMouthCues,
  cueAt,
  detectVoiceSegments,
  kanaToMoras,
  resolveMouthCues,
} from '@/lib/interview/mouth-cues'

describe('kanaToMoras', () => {
  it('母音で形を決める', () => {
    const moras = kanaToMoras('カキクケコ')
    expect(moras.map((m) => m.shape)).toEqual(['a', 'i', 'u', 'e', 'o'])
  })

  it('拗音は1モーラ', () => {
    const moras = kanaToMoras('キャ')
    expect(moras).toHaveLength(1)
    expect(moras[0].shape).toBe('a')
  })

  it('長音は前の母音を伸ばす', () => {
    const moras = kanaToMoras('カー')
    expect(moras).toHaveLength(2)
    expect(moras[0].shape).toBe('a')
    expect(moras[1].shape).toBe('a')
  })

  it('ンとッは閉じる', () => {
    expect(kanaToMoras('ン')[0].shape).toBe('n')
    expect(kanaToMoras('ッ')[0].shape).toBe('n')
  })

  it('？は開け閉めのみ', () => {
    const m = kanaToMoras('？')[0]
    expect(m.amplitudeOnly).toBe(true)
    expect(m.shape).toBeNull()
  })

  it('無声化しやすい音を文末で弱める', () => {
    const moras = kanaToMoras('デス')
    expect(moras[moras.length - 1].weight).toBe(0.3)
  })
})

describe('detectVoiceSegments', () => {
  it('無音150msで区切る', () => {
    const sr = 1000 // 1 sample = 1ms
    const samples = new Float32Array(1000)
    // 0-200ms 声、200-400ms 無音、400-700ms 声
    for (let i = 0; i < 200; i++) samples[i] = 0.5
    for (let i = 400; i < 700; i++) samples[i] = 0.5
    const segs = detectVoiceSegments(samples, sr)
    expect(segs.length).toBe(2)
    expect(segs[0].start).toBeCloseTo(0, 1)
    expect(segs[0].end).toBeLessThan(0.25)
    expect(segs[1].start).toBeGreaterThan(0.35)
  })
})

describe('buildMouthCues / cueAt', () => {
  it('句と区間が1対1なら均等に並べる', () => {
    const cues = buildMouthCues(
      [{ kana: 'アオウ', pause: true }],
      [{ start: 0, end: 0.3 }],
    )
    expect(cues).toHaveLength(3)
    expect(cues[0].shape).toBe('a')
    expect(cues[1].shape).toBe('o')
    expect(cues[2].shape).toBe('u')
    expect(cueAt(cues, 0.05).shape).toBe('a')
    expect(cueAt(cues, 0.15).shape).toBe('o')
  })

  it('？を含む句は開け閉めのみ', () => {
    const cues = buildMouthCues(
      [{ kana: 'エー？ビー', pause: true }],
      [{ start: 0, end: 0.4 }],
    )
    expect(cues.every((c) => c.shape === null)).toBe(true)
  })

  it('サーバー cues を優先する', () => {
    const cues = resolveMouthCues({
      reading: [{ kana: 'ア', pause: true }],
      serverCues: [{ start_ms: 0, end_ms: 100, shape: 'i' }],
    })
    expect(cues).toHaveLength(1)
    expect(cues[0].shape).toBe('i')
  })
})
