import type { ErrorEvent, EventHint } from '@sentry/nextjs'
import * as Sentry from '@sentry/nextjs'
import { sentrySharedOptions } from '@/lib/sentry'
import nextConfig from '../../next.config'

const originalEnv = process.env
const dsn = 'https://public@example.invalid/1'
type Client = NonNullable<ReturnType<typeof Sentry.init>>
type Transport = NonNullable<ReturnType<Client['getTransport']>>

beforeEach(() => {
  process.env = {
    NODE_ENV: 'test',
    SENTRY_DSN: dsn,
    SENTRY_RELEASE: 'release-from-deploy',
    NEXT_PUBLIC_SENTRY_ROUTES: nextConfig.env?.NEXT_PUBLIC_SENTRY_ROUTES,
  }
})

afterEach(() => {
  process.env = originalEnv
})

describe('Sentry の送信前フィルター', () => {
  it('画面とスタック位置を残し、ユーザーが入力できる値と添付を除去する', () => {
    const input = 'テスト太郎 user@example.invalid 090-0000-0000 履歴書のテスト入力'
    const event: ErrorEvent = {
      type: undefined,
      event_id: 'a'.repeat(32),
      environment: input,
      release: input,
      message: input,
      request: {
        url: 'https://school-name.example.invalid/company/user-42?search=private#private',
        headers: { 'X-Request-ID': input, 'X-Custom': input, 'User-Agent': 'Chrome/120' },
        query_string: input,
        cookies: { session: input },
        data: { resume: input },
      },
      user: { id: 'user-42', email: 'user@example.invalid' },
      extra: { form: input },
      contexts: { form: { name: input } },
      tags: { school: input },
      breadcrumbs: [{ category: 'ui.input', message: input }],
      exception: {
        values: [{
          type: 'TypeError',
          value: input,
          stacktrace: {
            frames: [{
              filename: 'https://school-name.example.invalid/_next/static/chunks/a1b2c3d4.js?secret=private',
              function: input,
              lineno: 12,
              colno: 34,
              context_line: input,
              vars: { form: input },
            }, { filename: `data:text/javascript,${input}`, lineno: 2 }],
          },
        }],
      },
    }
    const hint: EventHint = { attachments: [{ filename: 'resume.txt', data: input }] }
    const out = sentrySharedOptions()?.beforeSend(event, hint)

    expect(out).toEqual({
      event_id: 'a'.repeat(32),
      platform: 'javascript',
      environment: 'test',
      release: 'release-from-deploy',
      transaction: '/company/[id]',
      contexts: { browser: { name: 'Chrome' } },
      exception: {
        values: [{
          type: 'TypeError',
          value: '[Filtered]',
          stacktrace: { frames: [{ filename: '/_next/static/chunks/a1b2c3d4.js', lineno: 12, colno: 34 }] },
        }],
      },
    })
    expect(hint.attachments).toEqual([])
    expect(event.message).toBe(input)
  })

  it.each([
    ['/company/results', '/company/results'],
    ['/admin/companies/user-42/info', '/admin/companies/[id]/info'],
    ['/api/bff/synthetic/path', '/api/bff/[...path]'],
    ['/api/ability-assessments', '/api/ability-assessments/[[...path]]'],
    ['/unregistered/private-name', undefined],
  ])('URL %s は登録済みのルート名だけに変換する', (url, route) => {
    const out = sentrySharedOptions()?.beforeSend({ type: undefined, request: { url } })
    expect(out?.transaction).toBe(route)
    expect(out?.request).toBeUndefined()
  })

  it('Next.js のサーバー例外でもルート名とビルド済みチャンクの位置が残る', () => {
    const out = sentrySharedOptions()?.beforeSend({
      type: undefined,
      contexts: { nextjs: { router_path: '/company/[id]/page' } },
      exception: {
        values: [{ stacktrace: { frames: [{
          filename: 'C:\\work\\frontend\\.next\\server\\chunks\\ssr\\[root-of-the-server]__04tucutjfln_s._.js',
          lineno: 44,
          colno: 5,
        }] } }],
      },
    })
    expect(out?.transaction).toBe('/company/[id]')
    expect(out?.exception?.values?.[0].stacktrace?.frames).toEqual([{
      filename: '/.next/server/chunks/ssr/[root-of-the-server]__04tucutjfln_s._.js',
      lineno: 44,
      colno: 5,
    }])
  })

  it.each(['complete_pending', '氏名の合成データ'])('面接録画の固定ステージだけを集計する (%s)', (stage) => {
    const out = sentrySharedOptions()?.beforeSend({
      type: undefined,
      tags: { feature: 'interview_video_upload', video_upload_stage: stage, name: 'テスト太郎' },
    })
    expect(out?.tags).toEqual(stage === 'complete_pending'
      ? { feature: 'interview_video_upload', video_upload_stage: 'complete_pending' }
      : undefined)
  })

  it('メッセージだけのイベントと独自の例外名も定型値に置き換える', () => {
    const options = sentrySharedOptions()
    expect(options?.beforeSend({ type: undefined, message: 'フォームの合成データ' })?.message).toBe('[Filtered]')
    const out = options?.beforeSend({
      type: undefined,
      exception: { values: [{ type: 'テスト氏名', value: '合成データ' }] },
    })
    expect(out?.exception?.values).toEqual([{ type: 'Error', value: '[Filtered]' }])
    expect(options?.beforeBreadcrumb({ category: 'ui.click', message: 'フォームの合成データ' })).toBeNull()
  })

  it('伏字処理中に例外が発生したイベントを捨てる', () => {
    const event: ErrorEvent = {
      type: undefined,
      get request(): never { throw new Error('読み取り失敗') },
    }
    expect(sentrySharedOptions()?.beforeSend(event)).toBeNull()
  })

  it('SDK の送信処理は許可リストを通ったイベントだけを渡す', async () => {
    const sent: unknown[] = []
    const transport: Transport = {
      async send(envelope) {
        if (envelope[1].length) sent.push(envelope[1])
        return { statusCode: 200 }
      },
      async flush() { return true },
    }
    const client = Sentry.init({
      ...sentrySharedOptions(),
      defaultIntegrations: false,
      transport: () => transport,
    })
    try {
      client?.sendEvent({ type: undefined, message: 'フィルター未処理の合成データ' })
      client?.captureEvent({ message: 'フィルターに渡す合成データ' })
      expect(await client?.flush(1000)).toBe(true)
      expect(sent).toHaveLength(1)
      expect(sent[0]).toEqual([[{ type: 'event' }, expect.objectContaining({ message: '[Filtered]' })]])
    } finally {
      await client?.close()
    }
  })
})

describe('Sentry の収集設定', () => {
  it('公開 DSN もサーバー DSN もなければ初期化しない', () => {
    delete process.env.SENTRY_DSN
    expect(sentrySharedOptions()).toBeNull()
  })

  it('公開 DSN と公開設定で初期化できる', () => {
    delete process.env.SENTRY_DSN
    process.env.NEXT_PUBLIC_SENTRY_DSN = dsn
    process.env.NEXT_PUBLIC_SENTRY_ERROR_SAMPLE_RATE = '0.25'
    expect(sentrySharedOptions()).toMatchObject({ dsn, sampleRate: 0.25, tracesSampleRate: 0 })
  })

  it.each([['0', 0], ['1', 1], ['abc', 0], ['1.1', 0], ['-0.1', 0], ['', 1]])(
    '例外のサンプリング率 %s を %s にする',
    (value, sampleRate) => {
      process.env.SENTRY_ERROR_SAMPLE_RATE = value
      expect(sentrySharedOptions()?.sampleRate).toBe(sampleRate)
    },
  )

  it('SDK に個人情報や例外以外の収集を無効化する設定を渡す', () => {
    const options = sentrySharedOptions()
    expect(options).toMatchObject({
      dataCollection: {
        userInfo: false,
        cookies: false,
        httpBodies: [],
        genAI: { inputs: false, outputs: false },
        databaseQueryData: false,
        queues: false,
      },
      tracesSampleRate: 0,
      replaysSessionSampleRate: 0,
      replaysOnErrorSampleRate: 0,
      sendClientReports: false,
    })
    const defaults = ['BrowserSession', 'ProcessSession', 'Breadcrumbs', 'HttpContext'].map((name) => ({ name }))
    expect(options?.integrations(defaults).map(({ name }) => name)).toEqual(['ApprovedErrorEventsOnly', 'HttpContext'])
    expect(options?.beforeSendLog()).toBeNull()
    expect(options?.beforeSendMetric()).toBeNull()
  })
})
