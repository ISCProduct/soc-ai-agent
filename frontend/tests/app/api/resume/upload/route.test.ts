import { NextRequest } from 'next/server'
import { POST } from '@/app/api/resume/upload/route'

/**
 * 履歴書の中継は本文を formData() で丸ごと展開する。ミドルウェアの本文上限を 32MB に上げたので
 * （SOCAIAGENT-844）、未ログインや上限超えは本文を読む前に断り、frontend のメモリに載せない。
 */
describe('履歴書アップロードの中継', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  function request(headers: Record<string, string>) {
    return new NextRequest('http://localhost/api/resume/upload', { method: 'POST', body: 'x', headers })
  }

  it('ログインしていなければ、本文を読まずに 401 を返す', async () => {
    global.fetch = jest.fn() as typeof fetch
    const req = request({ 'Content-Length': '1' })
    const formData = jest.spyOn(req, 'formData')

    const res = await POST(req)

    expect(res.status).toBe(401)
    expect(formData).not.toHaveBeenCalled()
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('本文が上限を超えると申告されたら、読まずに 413 を返す', async () => {
    global.fetch = jest.fn() as typeof fetch
    const req = request({ 'X-User-Token': 't', 'Content-Length': String(32 * 1024 * 1024 + 1) })
    const formData = jest.spyOn(req, 'formData')

    const res = await POST(req)

    expect(res.status).toBe(413)
    expect(formData).not.toHaveBeenCalled()
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('上限ちょうどまでは Backend へ送る', async () => {
    global.fetch = jest.fn(async () => new Response(JSON.stringify({ document: { id: 1 } }), { status: 200 })) as typeof fetch
    const req = request({ 'X-User-Token': 't', 'Content-Length': String(32 * 1024 * 1024) })
    jest.spyOn(req, 'formData').mockResolvedValue(new FormData())

    const res = await POST(req)

    expect(res.status).toBe(200)
    expect(global.fetch).toHaveBeenCalledTimes(1)
  })
})
