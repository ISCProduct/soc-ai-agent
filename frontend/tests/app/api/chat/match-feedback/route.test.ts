import { NextRequest } from 'next/server'
import { POST } from '@/app/api/chat/match-feedback/route'

describe('POST /api/chat/match-feedback', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })

  it('Backend へ本文と認証ヘッダを転送する', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers({ 'content-type': 'application/json' }),
      text: async () => '{"ok":true}',
    } as Response)

    const request = new NextRequest('http://localhost/api/chat/match-feedback', {
      method: 'POST',
      body: JSON.stringify({ match_id: 3, verdict: 'fit' }),
      headers: {
        'Content-Type': 'application/json',
        'X-User-ID': '7',
        'X-User-Token': 'test-token',
      },
    })
    const response = await POST(request)

    expect(response.status).toBe(200)
    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/chat\/match-feedback$/),
      expect.objectContaining({
        method: 'POST',
        headers: expect.objectContaining({
          'X-User-ID': '7',
          'X-User-Token': 'test-token',
        }),
      }),
    )
  })
})
