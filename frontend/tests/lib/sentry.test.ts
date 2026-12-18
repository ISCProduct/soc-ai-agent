import {
  scrubSentryBreadcrumb,
  scrubSentryEvent,
  scrubSentrySpan,
  sentrySharedOptions,
  tracesSampleRateFrom,
  type SentrySpan,
} from '@/lib/sentry'
import type { Breadcrumb, ErrorEvent } from '@sentry/nextjs'

describe('scrubSentryEvent', () => {
  it('認証ヘッダーとボディを落とす', () => {
    const event = {
      request: {
        data: { resume_text: '秘密' },
        cookies: { session: 'abc' },
        query_string: 'email=a@b.com',
        headers: {
          Authorization: 'Bearer secret',
          Cookie: 'a=1',
          'X-Admin-Token': 'admin',
          'X-Request-ID': 'keep',
          'Content-Type': 'application/json',
        },
      },
    } as unknown as ErrorEvent

    const out = scrubSentryEvent(event)
    expect(out).not.toBeNull()
    expect(out?.request?.data).toBeUndefined()
    expect(out?.request?.cookies).toBeUndefined()
    expect(out?.request?.query_string).toBe('')
    expect(out?.request?.headers?.Authorization).toBeUndefined()
    expect(out?.request?.headers?.Cookie).toBeUndefined()
    expect(out?.request?.headers?.['X-Admin-Token']).toBeUndefined()
    expect(out?.request?.headers?.['X-Request-ID']).toBe('keep')
  })

  // 経路証明・BFF内部トークンは本番の全リクエストに載る(#1407)。
  // Sentry へ流れると ALB 直叩きで CloudFront 経由と誤認させ、
  // 詐称した X-Forwarded-For を BFF に署名させられる。
  it.each(['X-Origin-Token', 'x-origin-token', 'X-Internal-Token'])(
    '%s を落とす（経路証明トークンの漏洩）',
    (header) => {
      const event = {
        request: { headers: { [header]: 'origin-secret', 'X-Request-ID': 'keep' } },
      } as unknown as ErrorEvent

      const out = scrubSentryEvent(event)
      expect(out?.request?.headers?.[header]).toBeUndefined()
      expect(JSON.stringify(out)).not.toContain('origin-secret')
      expect(out?.request?.headers?.['X-Request-ID']).toBe('keep')
    },
  )
})

// httpContextIntegration が window.location.href をそのまま request.url に入れるため、
// query_string を空にするだけでは足りない。クエリにトークンを載せる画面が実在する:
//   /verify-email?token= / /company-portal/setup?token= / /auth/callback?code=
describe('scrubSentryEvent の URL', () => {
  it('request.url のクエリを落とす', () => {
    const event = {
      request: { url: 'https://shukatsu-ai.jp/verify-email?token=ONETIME', query_string: 'token=ONETIME' },
    } as unknown as ErrorEvent

    const out = scrubSentryEvent(event)
    expect(out?.request?.url).toBe('https://shukatsu-ai.jp/verify-email')
    expect(out?.request?.url).not.toContain('ONETIME')
  })

  it('Referer も落とす（遷移元のクエリにトークンが載る）', () => {
    const event = {
      request: { headers: { Referer: 'https://shukatsu-ai.jp/auth/callback?code=ONETIME' } },
    } as unknown as ErrorEvent

    expect(scrubSentryEvent(event)?.request?.headers?.Referer).toBeUndefined()
  })
})

// パンくずは beforeSend の対象外。fetch/navigation の URL をそのまま持つ。
describe('scrubSentryBreadcrumb', () => {
  it('fetch のURLからクエリを落とす', () => {
    const out = scrubSentryBreadcrumb({
      category: 'fetch',
      data: { url: '/api/auth/verify-email?token=ONETIME' },
    } as Breadcrumb)
    expect(out?.data?.url).toBe('/api/auth/verify-email')
  })

  it('画面遷移の from/to からクエリを落とす', () => {
    const out = scrubSentryBreadcrumb({
      category: 'navigation',
      data: { from: '/results?session=abc', to: '/verify-email?token=ONETIME' },
    } as Breadcrumb)
    expect(out?.data?.from).toBe('/results')
    expect(out?.data?.to).toBe('/verify-email')
  })

  it('console のパンくずは丸ごと捨てる（何が載るか読めない）', () => {
    expect(scrubSentryBreadcrumb({ category: 'console', message: '秘密' } as Breadcrumb)).toBeNull()
  })
})

describe('sentrySharedOptions の収集範囲', () => {
  const original = process.env.SENTRY_DSN
  afterEach(() => {
    if (original === undefined) delete process.env.SENTRY_DSN
    else process.env.SENTRY_DSN = original
  })

  it('DSN が無ければ null（初期化しない）', () => {
    delete process.env.SENTRY_DSN
    delete process.env.NEXT_PUBLIC_SENTRY_DSN
    expect(sentrySharedOptions()).toBeNull()
  })

  // v11 は dataCollection を省くとユーザー情報・Cookie・リクエスト本文・IP・DBクエリまで集める。
  // 学生の個人情報を扱うため、v10 の既定（収集しない）に明示で固定する。
  it('v10 相当の最小収集に固定する（dataCollection を省かない）', () => {
    process.env.SENTRY_DSN = 'https://key@o0.ingest.sentry.io/0'
    const opts = sentrySharedOptions() as unknown as Record<string, unknown>
    expect(opts).not.toHaveProperty('sendDefaultPii')
    expect(opts.dataCollection).toMatchObject({
      userInfo: false,
      cookies: false,
      httpBodies: [],
      genAI: { inputs: false, outputs: false },
      databaseQueryData: false,
      queues: false,
    })
  })
})

describe('tracesSampleRateFrom', () => {
  it.each([
    [undefined, 0.1],
    ['', 0.1],
    ['0.25', 0.25],
    ['0', 0],
    ['1', 1],
    ['abc', 0.1],
    ['1.5', 0.1],
    ['-0.1', 0.1],
  ])('%s → %s', (raw, want) => {
    expect(tracesSampleRateFrom(raw)).toBe(want)
  })
})

describe('scrubSentrySpan', () => {
  const span = (name: string, attributes: Record<string, unknown>) =>
    ({
      trace_id: 't',
      span_id: 's',
      name,
      start_timestamp: 0,
      status: 'ok',
      is_segment: false,
      attributes,
    }) as unknown as SentrySpan

  // fetch / ページ遷移の span は URL をそのまま持つ。トークン付きの画面が実在する
  it('名前と URL の属性からクエリとフラグメントを落とす', () => {
    const out = scrubSentrySpan(
      span('GET https://shukatsu-ai.jp/verify-email?token=ONETIME', {
        'url.full': 'https://shukatsu-ai.jp/verify-email?token=ONETIME#x',
        'http.url': '/company-portal/setup?token=INVITE',
        'url.query': 'token=ONETIME',
        'http.query': '?token=ONETIME',
        'url.fragment': 'x',
        'http.request.method': 'GET',
      }),
    )
    expect(out.name).toBe('GET https://shukatsu-ai.jp/verify-email')
    expect(out.attributes['url.full']).toBe('https://shukatsu-ai.jp/verify-email')
    expect(out.attributes['http.url']).toBe('/company-portal/setup')
    expect(out.attributes).not.toHaveProperty('url.query')
    expect(out.attributes).not.toHaveProperty('http.query')
    expect(out.attributes).not.toHaveProperty('url.fragment')
    expect(out.attributes['http.request.method']).toBe('GET')
  })

  it('クエリの無い span は変えない', () => {
    const out = scrubSentrySpan(span('/company/[id]', { 'sentry.op': 'pageload' }))
    expect(out.name).toBe('/company/[id]')
  })
})

describe('sentrySharedOptions のトレース', () => {
  const original = { ...process.env }
  afterEach(() => {
    process.env = { ...original }
  })

  it('既定で1割のトレースを送り、span の除去とヘルスチェックの除外を設定する', () => {
    process.env.SENTRY_DSN = 'https://key@o0.ingest.sentry.io/0'
    delete process.env.SENTRY_TRACES_SAMPLE_RATE
    delete process.env.NEXT_PUBLIC_SENTRY_TRACES_SAMPLE_RATE
    const opts = sentrySharedOptions()
    expect(opts?.tracesSampleRate).toBe(0.1)
    expect(opts?.beforeSendSpan).toBe(scrubSentrySpan)
    expect(opts?.ignoreSpans).toEqual(expect.arrayContaining([expect.any(RegExp)]))
    expect(opts?.ignoreSpans?.some((p) => p instanceof RegExp && p.test('GET /api/healthz'))).toBe(true)
    expect(opts?.ignoreSpans?.some((p) => p instanceof RegExp && p.test('GET /edge-healthz'))).toBe(true)
  })

  it('SENTRY_TRACES_SAMPLE_RATE で率を変えられる', () => {
    process.env.SENTRY_DSN = 'https://key@o0.ingest.sentry.io/0'
    process.env.SENTRY_TRACES_SAMPLE_RATE = '0.5'
    expect(sentrySharedOptions()?.tracesSampleRate).toBe(0.5)
  })

  it('0 ならトレースを止める（上流の sampled 判断でも送らないよう未設定にする）', () => {
    process.env.SENTRY_DSN = 'https://key@o0.ingest.sentry.io/0'
    process.env.SENTRY_TRACES_SAMPLE_RATE = '0'
    expect(sentrySharedOptions()?.tracesSampleRate).toBeUndefined()
  })
})
