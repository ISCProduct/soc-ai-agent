import { NextRequest } from 'next/server'
import { POST } from '@/app/api/companies/interview-hints/route'

describe('企業別面接ヒントAPI', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })

  it('RAGが失敗した場合はエラーを返し、空の成功レスポンスにしない', async () => {
    global.fetch = jest.fn()
      .mockResolvedValueOnce({
        ok: false,
        status: 503,
        json: async () => ({ error: '企業の面接傾向を取得できませんでした' }),
      } as Response)

    const request = new NextRequest('http://localhost/api/companies/interview-hints', {
      method: 'POST',
      body: JSON.stringify({ company_name: 'テスト株式会社', position: 'エンジニア' }),
      headers: { 'Content-Type': 'application/json' },
    })
    const response = await POST(request)

    expect(response.status).toBe(502)
    await expect(response.json()).resolves.toEqual({
      error: '企業の面接傾向を取得できませんでした',
    })
    expect(global.fetch).toHaveBeenCalledWith(
      'http://localhost:8080/api/companies/interview-hints',
      expect.objectContaining({
        method: 'POST',
      }),
    )
  })

  it('実クライアントIPと認証情報をBackendへ転送し、予算超過の応答を返す', async () => {
    const originalEnv = process.env
    process.env = {
      ...originalEnv,
      BFF_INTERNAL_TOKEN: 'test-internal-token',
      TRUSTED_PROXY_HOPS: '2',
      CLOUDFRONT_ORIGIN_TOKEN: 'test-origin-token',
    }
    try {
      global.fetch = jest.fn().mockResolvedValue({
        ok: false,
        status: 429,
        json: async () => ({ error: 'AI利用上限に達しました', code: 'ai_budget_exceeded' }),
      } as Response)
      const request = new NextRequest('http://localhost/api/companies/interview-hints', {
        method: 'POST',
        body: JSON.stringify({ company_name: 'テスト株式会社' }),
        headers: {
          'Content-Type': 'application/json',
          'X-Forwarded-For': '192.0.2.10, 192.0.2.20',
          'X-Origin-Token': 'test-origin-token',
          'X-User-ID': '1',
          'X-User-Token': 'test-user-token',
        },
      })

      const response = await POST(request)

      expect(global.fetch).toHaveBeenCalledWith(
        expect.stringMatching(/\/api\/companies\/interview-hints$/),
        expect.objectContaining({
          headers: expect.objectContaining({
            'X-Client-IP': '192.0.2.10',
            'X-Internal-Token': 'test-internal-token',
            'X-User-ID': '1',
            'X-User-Token': 'test-user-token',
          }),
        }),
      )
      expect(response.status).toBe(429)
      await expect(response.json()).resolves.toEqual({
        error: 'AI利用上限に達しました',
        code: 'ai_budget_exceeded',
      })
    } finally {
      process.env = originalEnv
    }
  })

  it('企業名が空の場合は入力エラーを返す', async () => {
    global.fetch = jest.fn()
    const request = new NextRequest('http://localhost/api/companies/interview-hints', {
      method: 'POST',
      body: JSON.stringify({ company_name: '  ' }),
      headers: { 'Content-Type': 'application/json' },
    })

    const response = await POST(request)

    expect(response.status).toBe(400)
    expect(global.fetch).not.toHaveBeenCalled()
  })
})
