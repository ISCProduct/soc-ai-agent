/**
 * 保存 API の本文が返らないと、面接の回答待ちが解けない。
 * ヘッダー受信後の本文読み込みまで 15 秒で打ち切る。
 */
import { interviewApi } from '@/lib/interview'

jest.mock('@/lib/auth/index', () => ({
  authService: {
    ensureFreshUserToken: jest.fn().mockResolvedValue(undefined),
    getUserFetchHeaders: () => ({ 'X-User-Token': 'jwt' }),
  },
}))

describe('saveRealtimeUtterance の本文待ち', () => {
  afterEach(() => {
    jest.useRealTimers()
    jest.restoreAllMocks()
  })

  it('本文が返らない保存は 15 秒で失敗する', async () => {
    jest.useFakeTimers()
    global.fetch = jest.fn((_url: RequestInfo | URL, init?: RequestInit) => {
      const signal = init?.signal
      return Promise.resolve({
        ok: true,
        json: () => new Promise((_resolve, reject) => {
          signal?.addEventListener('abort', () => {
            reject(Object.assign(new Error('aborted'), { name: 'AbortError' }))
          })
        }),
        text: async () => '',
      } as Response)
    }) as unknown as typeof fetch

    const pending = interviewApi.saveRealtimeUtterance(1, {
      role: 'user',
      text: '回答',
      client_utterance_id: 'answer-1',
      company_name: '',
      company_reading: '',
      position: '',
      company_info: '',
      company_id: 0,
      company_type: 'general',
      total_questions: 1,
    })
    let settled = false
    void pending.then(() => { settled = true }, () => { settled = true })
    await jest.advanceTimersByTimeAsync(15_000)
    await Promise.resolve()
    expect(settled).toBe(true)
    await expect(pending).rejects.toThrow('通信がタイムアウトしました')
  }, 10_000)
})
