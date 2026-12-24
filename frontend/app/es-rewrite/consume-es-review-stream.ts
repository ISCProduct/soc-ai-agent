import type { ReviewResult } from './types'

export const ES_REVIEW_STREAM_FAILED = '添削に失敗しました。再試行してください。'

type StreamHandlers = {
  onEvaluation: (result: ReviewResult) => void
  onComplete: (result: ReviewResult) => void
  onImproveError: (message: string) => void
}

/** Backend の SSE（evaluation → complete / improve_error）を読む（SOCAIAGENT-1041）。 */
export async function consumeEsReviewStream(response: Response, handlers: StreamHandlers): Promise<void> {
  if (!response.body) {
    throw new Error(ES_REVIEW_STREAM_FAILED)
  }

  const reader = response.body.getReader()
  const decoder = typeof TextDecoder !== 'undefined' ? new TextDecoder() : null
  const decodeBytes = (value?: Uint8Array): string => {
    // stream: true で文字の途中で切れたバイトを次のチャンクへ持ち越す。value なしは終端の flush
    if (decoder) return value ? decoder.decode(value, { stream: true }) : decoder.decode()
    if (!value) return ''
    let text = ''
    for (let i = 0; i < value.length; i += 1) text += String.fromCharCode(value[i])
    return text
  }
  let buffer = ''
  let sawTerminal = false

  try {
    while (true) {
      const { done, value } = await reader.read()
      buffer += decodeBytes(value)
      if (done) buffer += decodeBytes()
      const lines = buffer.split('\n')
      buffer = done ? '' : (lines.pop() ?? '')

      for (const line of lines) {
        if (!line.startsWith('data: ')) continue

        let data: {
          type?: string
          result?: ReviewResult
          message?: string
        }
        try {
          data = JSON.parse(line.slice(6)) as typeof data
        } catch {
          continue
        }

        if (data.type === 'evaluation' && data.result) {
          handlers.onEvaluation(data.result)
        } else if (data.type === 'complete' && data.result) {
          sawTerminal = true
          handlers.onComplete(data.result)
        } else if (data.type === 'improve_error') {
          sawTerminal = true
          handlers.onImproveError(String(data.message ?? ''))
        } else if (data.type === 'error') {
          sawTerminal = true
          throw new Error(String(data.message ?? ES_REVIEW_STREAM_FAILED))
        }
      }
      if (done) break
    }
  } finally {
    await reader.cancel().catch(() => undefined)
  }

  if (!sawTerminal) {
    throw new Error(ES_REVIEW_STREAM_FAILED)
  }
}