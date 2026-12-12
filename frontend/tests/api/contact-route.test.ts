import { NextRequest } from 'next/server'
import { POST } from '@/app/api/contact/route'

// お問い合わせの BFF（SOCAIAGENT-895）。本文をそのまま Backend へ渡し、
// ログイン中なら認証ヘッダーも転送する（Backend が user_id を紐づける）。
describe('POST /api/contact', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  it('本文と認証ヘッダーを Backend の /api/contact へ転送し、応答を返す', async () => {
    const fetchMock = jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(new Response(JSON.stringify({ id: 3 }), { status: 201 }))
    const body = JSON.stringify({ category: 'general', name: '合成 太郎', email: 'taro@example.com', body: '質問' })

    const res = await POST(
      new NextRequest('http://localhost:3000/api/contact', {
        method: 'POST',
        headers: { 'X-User-ID': 'u1', 'X-User-Token': 'tok' },
        body,
      }),
    )

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/contact$/),
      expect.objectContaining({
        method: 'POST',
        body,
        headers: expect.objectContaining({ 'Content-Type': 'application/json', 'X-User-Token': 'tok' }),
      }),
    )
    expect(res.status).toBe(201)
    expect(await res.json()).toEqual({ id: 3 })
  })
})
