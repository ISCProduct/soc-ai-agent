import { interviewApi } from '@/lib/interview'

describe('会話 Realtime の実験フラグ', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('session-info の realtime_experiment が true のときだけ実験経路にする', async () => {
    global.fetch = jest.fn(async () => ({
      ok: true,
      json: async () => ({ session_minutes: 10, realtime_experiment: true }),
    })) as unknown as typeof fetch
    await expect(interviewApi.getRealtimeSessionInfo()).resolves.toEqual({
      session_minutes: 10,
      realtime_experiment: true,
    })
  })

  it('フラグが無い応答は Turn のままにする', async () => {
    global.fetch = jest.fn(async () => ({
      ok: true,
      json: async () => ({ session_minutes: 10 }),
    })) as unknown as typeof fetch
    await expect(interviewApi.getRealtimeSessionInfo()).resolves.toMatchObject({ realtime_experiment: false })
  })
})
