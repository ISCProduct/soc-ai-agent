import { measureTransfer, type TransferTiming } from '@/lib/transfer-timing'

function streamOf(chunks: Uint8Array[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(controller) {
      for (const c of chunks) controller.enqueue(c)
      controller.close()
    },
  })
}

async function drain(stream: ReadableStream<Uint8Array>): Promise<number> {
  const reader = stream.getReader()
  let total = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) return total
    total += value.byteLength
  }
}

describe('measureTransfer', () => {
  it('流したバイト数と、受信開始から流し終わるまでの時間を1回だけ通知する', async () => {
    const clock = [1000, 1450] // 開始時刻の記録、流し終わり
    const now = () => clock.shift() as number
    const seen: TransferTiming[] = []

    const out = measureTransfer(streamOf([new Uint8Array(10), new Uint8Array(25)]), {
      waitedMs: 200,
      now,
      onDone: (t) => seen.push(t),
    })
    const received = await drain(out)

    expect(received).toBe(35)
    expect(seen).toEqual([{ bytes: 35, waitedMs: 200, streamMs: 450 }])
  })

  it('本文が空でも通知する', async () => {
    const seen: TransferTiming[] = []
    const out = measureTransfer(streamOf([]), { waitedMs: 5, now: () => 0, onDone: (t) => seen.push(t) })
    await drain(out)
    expect(seen).toEqual([{ bytes: 0, waitedMs: 5, streamMs: 0 }])
  })

  it('受け取り側が途中で読むのをやめたら、流し切れていないので通知しない', async () => {
    const seen: TransferTiming[] = []
    const out = measureTransfer(streamOf([new Uint8Array(10), new Uint8Array(10)]), {
      waitedMs: 1,
      now: () => 0,
      onDone: (t) => seen.push(t),
    })
    const reader = out.getReader()
    await reader.read()
    await reader.cancel()
    expect(seen).toEqual([])
  })
})
