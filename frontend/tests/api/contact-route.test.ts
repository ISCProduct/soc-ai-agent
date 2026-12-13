import { NextRequest } from 'next/server'
import { POST } from '@/app/api/contact/route'
import { CONTACT_BACKEND_400_BODY, CONTACT_BFF_400_BODY } from '@/tests/fixtures/contact'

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

  it('Backend の 400（{error, code}）は、利用者向けの理由だけを detail に入れて返す', async () => {
    jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(new Response(JSON.stringify(CONTACT_BACKEND_400_BODY), { status: 400 }))

    const res = await POST(
      new NextRequest('http://localhost:3000/api/contact', { method: 'POST', body: '{}' }),
    )

    expect(res.status).toBe(400)
    // 画面のテスト（tests/app/contact/page.test.tsx）はこの本文をそのまま受けて表示を確かめる
    expect(await res.json()).toEqual(CONTACT_BFF_400_BODY)
  })

  it('Content-Length が 64KB を超えたら Backend へ送らずに 413 を返す', async () => {
    const fetchMock = jest.spyOn(global, 'fetch')
    const res = await POST(
      new NextRequest('http://localhost:3000/api/contact', {
        method: 'POST',
        headers: { 'Content-Length': String(64 * 1024 + 1) },
        body: '{}',
      }),
    )
    expect(res.status).toBe(413)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('Content-Length が無くても、読んだ本文が 64KB を超えたら 413 を返す（マルチバイトはバイト数で数える）', async () => {
    const fetchMock = jest.spyOn(global, 'fetch')
    // 1文字3バイト × 22,000 = 66,000 バイト（文字数では 64K 未満）
    const req = new NextRequest('http://localhost:3000/api/contact', { method: 'POST', body: 'あ'.repeat(22000) })
    expect(req.headers.get('content-length')).toBeNull()

    const res = await POST(req)
    expect(res.status).toBe(413)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('64KB ちょうどまでは Backend へ送る', async () => {
    const fetchMock = jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(new Response(JSON.stringify({ id: 1 }), { status: 201 }))
    const res = await POST(
      new NextRequest('http://localhost:3000/api/contact', { method: 'POST', body: 'a'.repeat(64 * 1024) }),
    )
    expect(res.status).toBe(201)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('Content-Length が無い大きな本文は、64KB を超えた時点で読むのをやめて 413 を返す', async () => {
    const fetchMock = jest.spyOn(global, 'fetch')
    const chunk = new Uint8Array(16 * 1024).fill(97)
    const total = 1024 * 1024
    let pulled = 0
    const stream = new ReadableStream<Uint8Array>({
      pull(controller) {
        if (pulled >= total) return controller.close()
        pulled += chunk.byteLength
        controller.enqueue(chunk)
      },
    })
    const req = new NextRequest('http://localhost:3000/api/contact', {
      method: 'POST',
      body: stream,
      duplex: 'half',
    })

    const res = await POST(req)
    expect(res.status).toBe(413)
    expect(fetchMock).not.toHaveBeenCalled()
    // 全量（1MB）を読み切っていない
    expect(pulled).toBeLessThan(total)
  })

  it('Backend の応答本文の読み取りに失敗したら、reject せずにエラー応答を返す', async () => {
    const broken = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.error(new Error('connection reset'))
      },
    })
    jest.spyOn(global, 'fetch').mockResolvedValue(new Response(broken, { status: 201 }))
    jest.spyOn(console, 'error').mockImplementation(() => {})

    const res = await POST(new NextRequest('http://localhost:3000/api/contact', { method: 'POST', body: '{}' }))
    expect(res.status).toBe(500)
  })
})
