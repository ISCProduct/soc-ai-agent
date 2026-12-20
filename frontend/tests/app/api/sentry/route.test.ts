const originalEnv = process.env
const publicDsn = 'https://public@example.invalid/1'

function request(lines: string[], size?: number) {
  const body = lines.join('\n')
  return new Request('https://school.example.invalid/api/sentry', {
    method: 'POST',
    body,
    headers: {
      'content-length': String(size ?? Buffer.byteLength(body)),
      origin: 'https://school.example.invalid',
      referer: 'https://school.example.invalid/privacy',
      cookie: 'session=synthetic',
    },
  })
}

beforeEach(() => {
  jest.resetModules()
  process.env = { NODE_ENV: 'test', NEXT_PUBLIC_SENTRY_DSN: publicDsn, NEXT_PUBLIC_SENTRY_ROUTES: '/privacy' }
})

afterEach(() => {
  jest.restoreAllMocks()
  process.env = originalEnv
})

it('固定の送信先へ再検査済みのイベントを渡し、Sentry の制限応答を返す', async () => {
  const fetch = jest.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(null, {
    status: 429,
    headers: { 'retry-after': '10', 'set-cookie': 'ignored=1' },
  }))
  const { POST } = await import('@/app/api/sentry/route')

  const response = await POST(request([
    JSON.stringify({ dsn: 'https://different@example.invalid/2' }),
    JSON.stringify({ type: 'event' }),
    JSON.stringify({
      event_id: 'a'.repeat(32),
      transaction: '/privacy',
      contexts: { browser: { name: 'Chrome' } },
      message: '個人情報の合成データ',
      extra: { form: '個人情報の合成データ' },
      exception: { values: [{
        type: 'Error',
        stacktrace: { frames: [{ filename: '/_next/static/chunks/synthetic-missing-asset.js', lineno: 1 }] },
      }] },
    }),
  ]))

  expect(response.status).toBe(429)
  expect(response.headers.get('retry-after')).toBe('10')
  expect(response.headers.has('set-cookie')).toBe(false)
  expect(fetch).toHaveBeenCalledTimes(1)
  const [target, init] = fetch.mock.calls[0]
  expect(new URL(String(target)).pathname).toBe('/api/1/envelope/')
  const headers = new Headers(init?.headers)
  for (const name of ['origin', 'referer', 'cookie']) expect(headers.has(name)).toBe(false)
  const body = await new Response(init?.body).text()
  const event = JSON.parse(body.split('\n')[2])
  expect(event).toMatchObject({
    transaction: '/privacy',
    contexts: { browser: { name: 'Chrome' } },
    exception: { values: [{ type: 'Error', value: '[Filtered]' }] },
  })
  expect(event.event_id).toMatch(/^[a-f0-9]{32}$/)
  expect(event.event_id).not.toBe('a'.repeat(32))
  expect(event.exception.values[0]).not.toHaveProperty('stacktrace')
  expect(event).not.toHaveProperty('extra')
})

it('添付、無効な形式、サイズ超過は転送しない', async () => {
  const fetch = jest.spyOn(globalThis, 'fetch')
  const { POST } = await import('@/app/api/sentry/route')
  expect((await POST(request(['{}', '{"type":"attachment"}', '{}']))).status).toBe(400)
  expect((await POST(request(['{}', '{"type":"event"}', '{']))).status).toBe(400)
  expect((await POST(request(['{}', '{"type":"event"}', '{}'], 64 * 1024 + 1))).status).toBe(413)
  expect(fetch).not.toHaveBeenCalled()
})

it('DSN 未設定時は中継を無効にする', async () => {
  delete process.env.NEXT_PUBLIC_SENTRY_DSN
  const { POST } = await import('@/app/api/sentry/route')
  expect((await POST(request(['{}']))).status).toBe(404)
})
