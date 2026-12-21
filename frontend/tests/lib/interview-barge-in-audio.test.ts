import { createBargeInAudio } from '@/app/interview/lib/bargeInAudio'

describe('割り込み回答の先頭音声', () => {
  it('直近の音声と確定後の音声を順番どおりに1つのWAVへ入れる', async () => {
    const capture = createBargeInAudio(4)
    capture.push(Int16Array.of(11, 12), true)
    capture.push(Int16Array.of(21, 22), true)
    capture.push(Int16Array.of(31, 32), true)
    const answer = capture.start()
    expect(answer).not.toBeNull()
    capture.push(Int16Array.of(41, 42), false)
    const audio = answer!.finish()
    const data = new DataView(await audio.arrayBuffer())
    expect(audio.type).toBe('audio/wav')
    expect(data.getUint32(24, true)).toBe(4)
    expect(data.getUint32(40, true)).toBe(12)
    expect(Array.from({ length: 6 }, (_, i) => data.getInt16(44 + i * 2, true))).toEqual([21, 22, 31, 32, 41, 42])
  })

  it('読み上げが終われば候補を破棄し、次の読み上げに持ち越さない', () => {
    const capture = createBargeInAudio(4)
    capture.push(Int16Array.of(1, 2), true)
    capture.push(Int16Array.of(3, 4), false)
    expect(capture.start()).toBeNull()
  })

  it('上限で通常の送信を要求し、超過分を保持しない', async () => {
    const capture = createBargeInAudio(1)
    capture.push(Int16Array.of(1), true)
    const answer = capture.start()
    expect(capture.push(new Int16Array(718), false)).toBe(false)
    expect(capture.push(new Int16Array(2), false)).toBe(true)
    const data = new DataView(await answer!.finish().arrayBuffer())
    expect(data.getUint32(40, true)).toBe(720 * 2)
  })
})
