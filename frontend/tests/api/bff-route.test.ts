import { NextRequest } from 'next/server'
import { DELETE, GET, POST, PUT } from '@/app/api/bff/[...path]/route'

// 画面が Backend を直接呼んでいた学生向けAPIの中継（SOCAIAGENT-683）。
// X-User-Token は middleware が Cookie から付けたものを引き継ぎ、画面へはトークンを返さない。
const ctx = (path: string) => ({ params: Promise.resolve({ path: path.split('/') }) })

describe('/api/bff/[...path]', () => {
  let fetchMock: jest.Mock
  let warn: jest.SpyInstance
  beforeEach(() => {
    warn = jest.spyOn(console, 'warn').mockImplementation(() => {})
    fetchMock = jest.fn().mockResolvedValue(new Response('{"ok":true}', { status: 200, headers: { 'Content-Type': 'application/json' } }))
    global.fetch = fetchMock
  })
  afterEach(() => warn.mockRestore())

  function backendCall() {
    const [url, init] = fetchMock.mock.calls[0]
    return { url: String(url), init: init as RequestInit, headers: (init as RequestInit).headers as Record<string, string> }
  }

  it.each(['admin/users', 'user/profile-secret', 'interviewsX', 'auth/refresh', 'user/growth-historyX', 'user/growth-history/extra'])('許可リストに無いパス %s は 404 で、Backend に送らない', async (path) => {
    const response = await GET(new NextRequest(`http://localhost:3000/api/bff/${path}`), ctx(path))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.each(['technologies', 'users/me/technologies'])('技術の登録で使う %s は Backend へ中継する（SOCAIAGENT-920）', async (path) => {
    const response = await GET(new NextRequest(`http://localhost:3000/api/bff/${path}?q=go`, { headers: { 'X-User-Token': 'cookie-jwt' } }), ctx(path))
    expect(response.status).toBe(200)
    expect(backendCall().url).toMatch(new RegExp(`/api/${path}\\?q=go$`))
  })

  it.each([
    ['technologies', POST],
    ['technologies', PUT],
    ['users/me/technologies', POST],
    ['users/me/technologies', DELETE],
  ] as const)('技術の %s は決めたメソッド以外を中継しない', async (path, handler) => {
    const response = await handler(new NextRequest(`http://localhost:3000/api/bff/${path}`, { method: handler === POST ? 'POST' : handler === PUT ? 'PUT' : 'DELETE' }), ctx(path))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('本人の技術は PUT で中継する', async () => {
    const request = new NextRequest('http://localhost:3000/api/bff/users/me/technologies', {
      method: 'PUT',
      headers: { 'content-type': 'application/json', 'X-User-Token': 'cookie-jwt' },
      body: '[]',
    })
    const response = await PUT(request, ctx('users/me/technologies'))
    expect(response.status).toBe(200)
    expect(backendCall().init.method).toBe('PUT')
  })

  it.each(['technologies/1', 'users/me/technologies/1', 'users/1/technologies'])('技術のパスに似た %s は 404', async (path) => {
    const response = await GET(new NextRequest(`http://localhost:3000/api/bff/${path}`), ctx(path))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('.. を含むパスは 404', async () => {
    const response = await GET(new NextRequest('http://localhost:3000/api/bff/interviews'), ctx('interviews/../admin/users'))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.each([['..'], ['%2e%2e'], ['a%2Fb'], ['']])('不正なパス要素 %p は Backend へ行かず 404', async (bad) => {
    const response = await GET(new NextRequest('http://localhost:3000/api/bff/interviews'), ctx(`interviews/${bad}`))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('middleware が付けた X-User-Token とクエリを Backend に引き継ぐ', async () => {
    const request = new NextRequest('http://localhost:3000/api/bff/interviews/trend?limit=5', {
      headers: { 'X-User-ID': '7', 'X-User-Token': 'cookie-jwt', 'X-Request-ID': 'req-1' },
    })
    await GET(request, ctx('interviews/trend'))
    const { url, headers } = backendCall()
    expect(url).toMatch(/\/api\/interviews\/trend\?limit=5$/)
    expect(headers['X-User-Token']).toBe('cookie-jwt')
    expect(headers['X-Request-ID']).toBe('req-1')
  })

  it('面接の multipart の本文と Content-Type をそのまま渡し、応答の本文も流す', async () => {
    fetchMock.mockResolvedValue(new Response('--b\r\naudio', { status: 200, headers: { 'Content-Type': 'multipart/mixed; boundary=b' } }))
    const form = new FormData()
    form.append('audio', new Blob(['wav-bytes']), 'a.wav')
    const outgoing = new Request('http://localhost:3000/x', { method: 'POST', body: form })
    const request = new NextRequest('http://localhost:3000/api/bff/interviews/5/turn', {
      method: 'POST',
      headers: { 'content-type': outgoing.headers.get('content-type') ?? '', 'X-User-Token': 'cookie-jwt' },
      body: await outgoing.arrayBuffer(),
    })
    const response = await POST(request, ctx('interviews/5/turn'))
    const { headers, init } = backendCall()
    expect(headers['Content-Type']).toMatch(/^multipart\/form-data; boundary=/)
    expect(new TextDecoder().decode(init.body as ArrayBuffer)).toContain('wav-bytes')
    expect(response.headers.get('Content-Type')).toBe('multipart/mixed; boundary=b')
    await expect(response.text()).resolves.toBe('--b\r\naudio')
  })

  // SOCAIAGENT-917: プロフィールの「以前と比べた伸び」。画面が Backend を直接呼ぶと X-User-Token が載らず 401 になっていた
  it('user/growth-history は middleware が付けた X-User-Token を付けて Backend に中継する', async () => {
    const request = new NextRequest('http://localhost:3000/api/bff/user/growth-history', { headers: { 'X-User-Token': 'cookie-jwt' } })
    const response = await GET(request, ctx('user/growth-history'))
    expect(response.status).toBe(200)
    const { url, headers } = backendCall()
    expect(url).toMatch(/\/api\/user\/growth-history$/)
    expect(headers['X-User-Token']).toBe('cookie-jwt')
  })

  it('user/growth-history で Backend が 401 を返したら、その状態と本文をそのまま返す', async () => {
    fetchMock.mockResolvedValue(Response.json({ error: 'ログインが必要です' }, { status: 401 }))
    const response = await GET(new NextRequest('http://localhost:3000/api/bff/user/growth-history'), ctx('user/growth-history'))
    expect(response.status).toBe(401)
    expect(await response.json()).toEqual({ error: 'ログインが必要です' })
  })

  it('user/growth-history は GET だけ中継し、POST は 404 で Backend に送らない', async () => {
    const request = new NextRequest('http://localhost:3000/api/bff/user/growth-history', { method: 'POST', body: '{}' })
    const response = await POST(request, ctx('user/growth-history'))
    expect(response.status).toBe(404)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('auth/user の応答からトークンを取り除く', async () => {
    fetchMock.mockResolvedValue(Response.json({ user_id: 7, email: 'a@example.com', token: 'admin-jwt', user_token: 'jwt' }))
    const response = await GET(new NextRequest('http://localhost:3000/api/bff/auth/user', { headers: { 'X-User-Token': 'cookie-jwt' } }), ctx('auth/user'))
    const body = await response.json()
    expect(body).toEqual({ user_id: 7, email: 'a@example.com' })
  })

  describe('ログイン・本登録・ゲスト作成', () => {
    const issued = { user_id: 7, email: 'a@example.com', name: '学生', user_token: 'new-jwt', refresh_token: 'new-refresh' }

    it.each(['auth/login', 'auth/register', 'auth/guest'])('%s はセッション Cookie を張り、画面へはトークンを返さない', async (path) => {
      fetchMock.mockResolvedValue(Response.json(issued))
      const request = new NextRequest(`http://localhost:3000/api/bff/${path}`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: 'http://localhost:3000', cookie: 'admin_token=previous-admin' },
        body: JSON.stringify({ email: 'a@example.com', password: 'x' }),
      })
      const response = await POST(request, ctx(path))
      const setCookie = response.headers.get('set-cookie') ?? ''
      expect(setCookie).toContain('user_token=new-jwt')
      expect(setCookie).toContain('refresh_token=new-refresh')
      expect(setCookie).toMatch(/admin_token=;/)
      const body = await response.json()
      expect(body).not.toHaveProperty('user_token')
      expect(body).not.toHaveProperty('refresh_token')
      expect(body.user_id).toBe(7)
    })

    it('管理者のログインは admin_token も Cookie に張る', async () => {
      fetchMock.mockResolvedValue(Response.json({ ...issued, token: 'admin-jwt' }))
      const request = new NextRequest('http://localhost:3000/api/bff/auth/login', { method: 'POST', headers: { 'content-type': 'application/json', origin: 'http://localhost:3000' }, body: '{}' })
      const response = await POST(request, ctx('auth/login'))
      expect(response.headers.get('set-cookie') ?? '').toContain('admin_token=admin-jwt')
      expect(await response.json()).not.toHaveProperty('token')
    })

    it('ログイン失敗（403 など）はそのまま返し、Cookie は張らない', async () => {
      fetchMock.mockResolvedValue(Response.json({ error: 'email_not_verified' }, { status: 403 }))
      const request = new NextRequest('http://localhost:3000/api/bff/auth/login', { method: 'POST', headers: { 'content-type': 'application/json', origin: 'http://localhost:3000' }, body: '{}' })
      const response = await POST(request, ctx('auth/login'))
      expect(response.status).toBe(403)
      expect(response.headers.get('set-cookie')).toBeNull()
      expect(await response.json()).toEqual({ error: 'email_not_verified' })
    })

    it('ログインには今のセッションのトークンを渡さない', async () => {
      fetchMock.mockResolvedValue(Response.json(issued))
      const request = new NextRequest('http://localhost:3000/api/bff/auth/login', {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: 'http://localhost:3000', 'X-User-ID': '1', 'X-User-Token': 'current-jwt' },
        body: '{}',
      })
      await POST(request, ctx('auth/login'))
      expect(backendCall().headers['X-User-Token']).toBeUndefined()
      expect(backendCall().headers['X-User-ID']).toBeUndefined()
    })

    it.each([
      [true, 'current-jwt'],
      [false, undefined],
    ])('本登録は promote_guest=%s のときだけゲストのセッションを渡す', async (promote, expected) => {
      fetchMock.mockResolvedValue(Response.json(issued))
      const request = new NextRequest('http://localhost:3000/api/bff/auth/register', {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: 'http://localhost:3000', 'X-User-Token': 'current-jwt' },
        body: JSON.stringify({ email: 'a@example.com', promote_guest: promote }),
      })
      await POST(request, ctx('auth/register'))
      expect(backendCall().headers['X-User-Token']).toBe(expected)
    })
  })

  it('Backend に届かなければ 502 系のエラーを返す', async () => {
    fetchMock.mockRejectedValue(new Error('down'))
    const response = await GET(new NextRequest('http://localhost:3000/api/bff/interviews'), ctx('interviews'))
    expect(response.status).toBeGreaterThanOrEqual(500)
  })

  it('面接動画の保持期間は許可リストに入り、Backend へ中継する', async () => {
    const request = new NextRequest('http://localhost:3000/api/bff/user/interview-video-retention', {
      headers: { 'X-User-Token': 'cookie-jwt' },
    })
    const response = await GET(request, ctx('user/interview-video-retention'))
    expect(response.status).toBe(200)
    expect(backendCall().url).toMatch(/\/api\/user\/interview-video-retention$/)
    expect(backendCall().headers['X-User-Token']).toBe('cookie-jwt')
  })
  describe('面接のターン転送の計測ログ (SOCAIAGENT-718)', () => {
    const multipart = (init: ResponseInit = { status: 200 }) =>
      new Response('--b\r\naudio', { ...init, headers: { 'Content-Type': 'multipart/mixed; boundary=b' } })
    const turnRequest = (path: string) =>
      new NextRequest(`http://localhost:3000/api/bff/${path}`, { method: 'POST', body: 'x', headers: { 'X-User-Token': 'cookie-jwt' } })

    it.each([
      ['interviews/5/turn', 'interviews/:id/turn'],
      ['interviews/12/start-turn', 'interviews/:id/start-turn'],
    ])('%s は本文・ステータス・Content-Type を変えず、流し終わったあとにログを1行出す', async (path, logged) => {
      fetchMock.mockResolvedValue(multipart())
      const response = await POST(turnRequest(path), ctx(path))
      expect(response.status).toBe(200)
      expect(response.headers.get('Content-Type')).toBe('multipart/mixed; boundary=b')
      expect(warn).not.toHaveBeenCalled() // 流し終わるまでは出さない
      await expect(response.text()).resolves.toBe('--b\r\naudio')
      expect(warn).toHaveBeenCalledTimes(1)
      expect(warn.mock.calls[0][0]).toMatch(
        new RegExp(`^\\[interview_turn_transfer\\] path=${logged} bytes=10 waited_ms=\\d+ stream_ms=\\d+$`),
      )
    })

    it('ログに実際の面接IDを含めない', async () => {
      fetchMock.mockResolvedValue(multipart())
      const response = await POST(turnRequest('interviews/987654/turn'), ctx('interviews/987654/turn'))
      await response.text()
      expect(String(warn.mock.calls[0][0])).not.toContain('987654')
    })

    it.each(['interviews/trend', 'interviews/5', 'interviews/abc/turn', 'interviews/5/turns', 'interviews/5/turn/x'])(
      '対象外の %s は測らず、ログを出さない',
      async (path) => {
        fetchMock.mockResolvedValue(multipart())
        const response = await POST(turnRequest(path), ctx(path))
        await response.text()
        expect(warn).not.toHaveBeenCalled()
      },
    )

    it('Backend が 500 を返したときも、そのステータスと本文で返す', async () => {
      fetchMock.mockResolvedValue(new Response('{"error":"boom"}', { status: 500, headers: { 'Content-Type': 'application/json' } }))
      const response = await POST(turnRequest('interviews/5/turn'), ctx('interviews/5/turn'))
      expect(response.status).toBe(500)
      await expect(response.text()).resolves.toBe('{"error":"boom"}')
    })

    it('本文のない応答（204）はそのまま返し、ログを出さない', async () => {
      fetchMock.mockResolvedValue(new Response(null, { status: 204 }))
      const response = await POST(turnRequest('interviews/5/turn'), ctx('interviews/5/turn'))
      expect(response.status).toBe(204)
      await response.text()
      expect(warn).not.toHaveBeenCalled()
    })

    it('途中で切れた応答ではログを出さない', async () => {
      const broken = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(new TextEncoder().encode('partial'))
          controller.error(new Error('reset'))
        },
      })
      fetchMock.mockResolvedValue(new Response(broken, { status: 200, headers: { 'Content-Type': 'multipart/mixed; boundary=b' } }))
      const response = await POST(turnRequest('interviews/5/turn'), ctx('interviews/5/turn'))
      await expect(response.text()).rejects.toThrow()
      expect(warn).not.toHaveBeenCalled()
    })
  })
})
