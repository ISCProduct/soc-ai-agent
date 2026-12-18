import { NextRequest } from 'next/server'
import { GET, PUT } from '@/app/api/notification-settings/route'

// SOCAIAGENT-603: 予定の通知の設定の BFF。
describe('/api/notification-settings', () => {
  const originalFetch = global.fetch
  const authHeaders = { 'X-User-ID': '7', 'X-User-Token': 'test-token' }
  const jsonReply = (status: number, body: string) =>
    ({
      ok: status < 400,
      status,
      headers: new Headers({ 'content-type': 'application/json' }),
      text: async () => body,
    }) as Response

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })

  it('GET は認証ヘッダを付けて Backend から取得する', async () => {
    global.fetch = jest.fn().mockResolvedValue(
      jsonReply(200, '{"schedule_day_before":true,"schedule_same_day":true,"schedule_email":false}'),
    )
    const response = await GET(new NextRequest('http://localhost/api/notification-settings', { headers: authHeaders }))

    expect(response.status).toBe(200)
    expect(await response.json()).toEqual({ schedule_day_before: true, schedule_same_day: true, schedule_email: false })
    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/notification-settings$/),
      expect.objectContaining({ headers: expect.objectContaining(authHeaders) }),
    )
  })

  it('PUT は本文と認証ヘッダを転送する', async () => {
    global.fetch = jest.fn().mockResolvedValue(
      jsonReply(200, '{"schedule_day_before":false,"schedule_same_day":true,"schedule_email":true}'),
    )
    const body = JSON.stringify({ schedule_day_before: false, schedule_same_day: true, schedule_email: true })
    const response = await PUT(
      new NextRequest('http://localhost/api/notification-settings', {
        method: 'PUT',
        body,
        headers: { 'Content-Type': 'application/json', ...authHeaders },
      }),
    )

    expect(response.status).toBe(200)
    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/notification-settings$/),
      expect.objectContaining({
        method: 'PUT',
        body,
        headers: expect.objectContaining({ 'Content-Type': 'application/json', ...authHeaders }),
      }),
    )
  })

  it('Backend のエラー（400）はそのまま返す', async () => {
    global.fetch = jest.fn().mockResolvedValue(jsonReply(400, '{"error":"bad","code":"VALIDATION_ERROR"}'))
    const response = await PUT(
      new NextRequest('http://localhost/api/notification-settings', { method: 'PUT', body: '{}', headers: authHeaders }),
    )
    expect(response.status).toBe(400)
  })

  it('Backend に届かなければ 5xx を返す', async () => {
    global.fetch = jest.fn().mockRejectedValue(new Error('ECONNREFUSED'))
    const response = await GET(new NextRequest('http://localhost/api/notification-settings', { headers: authHeaders }))
    expect(response.status).toBeGreaterThanOrEqual(500)
  })
})
