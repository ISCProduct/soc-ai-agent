import { realtimeOutputCutOff } from '@/app/interview/realtimeResponse'

describe('realtimeOutputCutOff', () => {
  it('max_output_tokens で不完全なら完了した質問にしない', () => {
    expect(realtimeOutputCutOff({
      type: 'response.done',
      response: { status: 'incomplete', status_details: { reason: 'max_output_tokens' } },
    })).toBe(true)
  })

  it('完了した応答は途中切れにしない', () => {
    expect(realtimeOutputCutOff({
      type: 'response.done',
      response: { status: 'completed', status_details: { reason: 'max_output_tokens' } },
    })).toBe(false)
  })

  it('上限以外で終わらなかった応答も、完了した質問にしない', () => {
    expect(realtimeOutputCutOff({
      type: 'response.done',
      response: { status: 'incomplete', status_details: { reason: 'content_filter' } },
    })).toBe(true)
    expect(realtimeOutputCutOff({
      type: 'response.done',
      response: { status: 'failed' },
    })).toBe(true)
    expect(realtimeOutputCutOff({
      type: 'response.done',
      response: { status: 'cancelled', status_details: { reason: 'client_cancelled' } },
    })).toBe(true)
  })

  it('status が無い response.done は完了した質問にしない', () => {
    expect(realtimeOutputCutOff({ type: 'response.done', response: {} })).toBe(true)
  })
})
