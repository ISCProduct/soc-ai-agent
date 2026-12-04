import { extractApiErrorMessage, InterviewCapacityError, INTERVIEW_CAPACITY_MESSAGE, parseMediaError } from '@/lib/interview/utils'
import { interviewApi } from '@/lib/interview'

describe('parseMediaError', () => {
  it('maps session Unauthorized to re-login guidance', () => {
    expect(parseMediaError(new Error('Unauthorized'))).toBe(
      'ログインの有効期限が切れました。再ログインしてから面接を開始してください。',
    )
  })

  it('maps OpenAI chat 401 to API key guidance', () => {
    expect(parseMediaError(new Error('chat error 401: incorrect API key'))).toBe(
      'AIサービスへの接続に失敗しました。（OpenAI APIキーを確認してください）',
    )
  })

  it('maps media permission errors', () => {
    expect(parseMediaError(new Error('NotAllowedError'))).toContain('マイクとカメラ')
  })
})

describe('extractApiErrorMessage', () => {
  it('extracts the error field from backend JSON error responses', () => {
    expect(extractApiErrorMessage('{"error":"内部エラーが発生しました","code":"INTERNAL_ERROR"}')).toBe(
      '内部エラーが発生しました',
    )
  })

  it('falls back to the raw body when it is not the expected JSON shape', () => {
    expect(extractApiErrorMessage('transcribe error: context deadline exceeded')).toBe(
      'transcribe error: context deadline exceeded',
    )
  })

  it('falls back to the raw body for JSON without an error field', () => {
    expect(extractApiErrorMessage('{"code":"INTERNAL_ERROR"}')).toBe('{"code":"INTERNAL_ERROR"}')
  })
})

describe('面接の同時数上限 (SOCAIAGENT-823)', () => {
  const originalFetch = global.fetch
  afterEach(() => global.fetch = originalFetch)

  it('上限エラーは理由と再試行の案内を表示する', () => {
    const msg = parseMediaError(new InterviewCapacityError())
    expect(msg).toBe(INTERVIEW_CAPACITY_MESSAGE)
    expect(msg).toContain('上限')
    expect(msg).toContain('待ってから')
  })

  it('startSession は 429 を InterviewCapacityError にする', async () => {
    global.fetch = jest.fn().mockResolvedValue(
      new Response('{"error":"x","code":"INTERVIEW_CAPACITY_FULL"}', { status: 429 }),
    ) as typeof fetch
    await expect(interviewApi.startSession(1, 2)).rejects.toBeInstanceOf(InterviewCapacityError)
  })

  it('同時数以外の 429（レート制限など）は上限エラーにしない', async () => {
    global.fetch = jest.fn().mockResolvedValue(
      new Response('{"error":"リクエストが多すぎます","code":"RATE_LIMITED"}', { status: 429 }),
    ) as typeof fetch
    await expect(interviewApi.startSession(1, 2)).rejects.toThrow('リクエストが多すぎます')
  })

  it('429 以外の失敗は汎用メッセージのまま', async () => {
    global.fetch = jest.fn().mockResolvedValue(new Response('{"error":"boom"}', { status: 400 })) as typeof fetch
    await expect(interviewApi.startSession(1, 2)).rejects.toThrow('boom')
  })
})
