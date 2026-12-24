/** jsdom 向けの ES添削ストリーム応答モック（SOCAIAGENT-1041） */

function asciiJson(value: unknown): string {
  // JSON.stringify の日本語を \uXXXX に落とし、jsdom でも壊れない ASCII だけの SSE にする
  return JSON.stringify(value).replace(/[^\u0020-\u007e]/g, (ch) => {
    const code = ch.charCodeAt(0)
    return `\\u${code.toString(16).padStart(4, '0')}`
  })
}

function encodeSseChunk(text: string): Uint8Array {
  const bytes = new Uint8Array(text.length)
  for (let i = 0; i < text.length; i += 1) bytes[i] = text.charCodeAt(i)
  return bytes
}

export function esReviewStreamFetchMock(result: Record<string, unknown>) {
  return sseFetchMock([
    { type: 'evaluation', result: { ...result, improved_text: '' } },
    { type: 'complete', result },
  ])
}

/** 評価のあと改善文だけ失敗する（improve_error）応答 */
export function esReviewImproveErrorFetchMock(result: Record<string, unknown>, message: string) {
  return sseFetchMock([
    { type: 'evaluation', result: { ...result, improved_text: '' } },
    { type: 'improve_error', message },
  ])
}

function sseFetchMock(events: unknown[]) {
  const chunks = events.map(event => encodeSseChunk(`data: ${asciiJson(event)}\n\n`))
  return {
    ok: true,
    body: {
      getReader: () => ({
        read: async () => (chunks.length ? { done: false, value: chunks.shift()! } : { done: true, value: undefined }),
        cancel: async () => undefined,
      }),
    },
  }
}