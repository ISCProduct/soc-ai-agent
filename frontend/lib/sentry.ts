import type { ErrorEvent, EventHint, StackFrame } from '@sentry/nextjs'

type Integration = ReturnType<typeof import('@sentry/nextjs').getDefaultIntegrations>[number]

const FILTERED = '[Filtered]'
const EXCEPTION_TYPES = new Set([
  'AggregateError', 'Error', 'EvalError', 'RangeError', 'ReferenceError',
  'SyntaxError', 'TypeError', 'URIError', 'AbortError', 'NetworkError',
])
const VIDEO_UPLOAD_STAGES = new Set(['legacy', 'begin', 'put', 'complete', 'complete_pending', 'unknown'])
const BROWSERS = new Set(['Edge', 'Opera', 'Chrome', 'Firefox', 'Safari'])

function routePatterns() {
  const routes = (process.env.NEXT_PUBLIC_SENTRY_ROUTES ?? '').split('\n').filter(Boolean)
  return routes.map((route) => {
    const segments = route.split('/').slice(1).filter(Boolean)
    const pattern = segments.map((segment) => {
      if (segment.startsWith('[[...')) return '(?:/[^/]+(?:/[^/]+)*)?'
      if (segment.startsWith('[...')) return '/[^/]+(?:/[^/]+)*'
      if (segment.startsWith('[')) return '/[^/]+'
      return '/' + segment.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    }).join('')
    const priority = segments.map((segment) => {
      if (segment.startsWith('[[') || segment.startsWith('[...')) return '1'
      return segment.startsWith('[') ? '2' : '3'
    }).join('') + '4'
    return { route, pattern: new RegExp(`^${pattern}/?$`), priority }
  }).sort((left, right) => right.priority.localeCompare(left.priority))
}

function browserName(userAgent: string | undefined): string | undefined {
  if (!userAgent) return undefined
  if (/\bEdg(?:A|iOS)?\//.test(userAgent)) return 'Edge'
  if (/\b(?:OPR|Opera)\//.test(userAgent)) return 'Opera'
  if (/\b(?:Chrome|HeadlessChrome|CriOS|Chromium)\//.test(userAgent)) return 'Chrome'
  if (/\b(?:Firefox|FxiOS)\//.test(userAgent)) return 'Firefox'
  if (/\bSafari\//.test(userAgent)) return 'Safari'
  return undefined
}

function scrubFrame({ filename, lineno, colno }: StackFrame): StackFrame[] {
  if (!filename) return []
  // ビルド済みの Next.js チャンク名と位置だけを残す。ホスト、絶対パス、関数名、変数は送らない。
  const path = filename.replaceAll('\\', '/').split(/[?#]/, 1)[0]
  const asset = path.match(/\/_next\/static\/chunks\/[a-zA-Z0-9_\[\]()-]{1,180}(?:\._)?\.js$/)
    ?? path.match(/\/(?:\.next\/)?server\/chunks\/(?:ssr\/)?[a-zA-Z0-9_\[\]()-]+(?:\._)?\.js$/)
  if (!asset) return []
  return [{
    filename: asset[0],
    lineno: Number.isSafeInteger(lineno) ? lineno : undefined,
    colno: Number.isSafeInteger(colno) ? colno : undefined,
  }]
}

export function sentrySharedOptions(runtime: 'browser' | 'server' = 'server') {
  const dsn = (runtime === 'server' && process.env.SENTRY_DSN?.trim()) || process.env.NEXT_PUBLIC_SENTRY_DSN?.trim()
  if (!dsn) return null

  const environment = process.env.APP_ENV || process.env.NEXT_PUBLIC_APP_ENV || process.env.NODE_ENV || 'development'
  const release = process.env.SENTRY_RELEASE || process.env.NEXT_PUBLIC_SENTRY_RELEASE || undefined
  const configuredRate = (runtime === 'server' && process.env.SENTRY_ERROR_SAMPLE_RATE?.trim())
    || process.env.NEXT_PUBLIC_SENTRY_ERROR_SAMPLE_RATE?.trim()
  const rate = Number(configuredRate || '1')
  const sampleRate = rate >= 0 && rate <= 1 ? rate : 0
  const routes = routePatterns()
  const approvedEvents = new WeakSet<object>()

  const approvedEventsOnly: Integration = {
    name: 'ApprovedErrorEventsOnly',
    setup(client) {
      // SDK が beforeSend を通さず生成する内部イベントや添付も送信しない。
      client.on('beforeEnvelope', ([, items]) => {
        for (let index = items.length - 1; index >= 0; index--) {
          const [header, payload] = items[index]
          if (header.type !== 'event' || typeof payload !== 'object' || payload === null || !approvedEvents.has(payload)) {
            items.splice(index, 1)
          }
        }
      })
    },
  }

  function beforeSend(event: ErrorEvent, hint?: EventHint): ErrorEvent | null {
    try {
      const url = event.request?.url
      const path = url ? new URL(url, 'https://local.invalid').pathname : undefined
      const routerPath = event.contexts?.nextjs?.router_path
      const normalizedRouterPath = typeof routerPath === 'string'
        ? routerPath.replace(/\/(?:page|route)$/, '') || '/'
        : undefined
      const route = routes.find(({ route }) => route === routerPath || route === normalizedRouterPath)?.route
        ?? (path ? routes.find(({ pattern }) => pattern.test(path))?.route : undefined)
        ?? routes.find(({ route }) => route === event.transaction)?.route
      const userAgent = Object.entries(event.request?.headers ?? {})
        .find(([key]) => key.toLowerCase() === 'user-agent')?.[1]
      const reportedBrowser = event.contexts?.browser?.name
      const browser = browserName(userAgent)
        ?? (typeof reportedBrowser === 'string' && BROWSERS.has(reportedBrowser) ? reportedBrowser : undefined)
      const stage = event.tags?.video_upload_stage
      const tags = event.tags?.feature === 'interview_video_upload'
        && typeof stage === 'string' && VIDEO_UPLOAD_STAGES.has(stage)
        ? { feature: 'interview_video_upload', video_upload_stage: stage }
        : undefined
      const values = event.exception?.values?.map((exception) => {
        const frames = exception.stacktrace?.frames?.flatMap(scrubFrame)
        const handled = exception.mechanism?.handled
        return {
          type: exception.type && EXCEPTION_TYPES.has(exception.type) ? exception.type : 'Error',
          value: FILTERED,
          stacktrace: frames?.length ? { frames } : undefined,
          mechanism: typeof handled === 'boolean' ? { type: 'generic', handled } : undefined,
        }
      })
      if (hint) hint.attachments = []

      // 不明なフィールドを持ち越さず、自由記述は定型値で伏字にする。
      const scrubbed: ErrorEvent = {
        type: undefined,
        event_id: /^[a-f0-9]{32}$/i.test(event.event_id ?? '') ? event.event_id : undefined,
        timestamp: Number.isFinite(event.timestamp) ? event.timestamp : undefined,
        platform: 'javascript',
        environment,
        release,
        transaction: route,
        contexts: browser ? { browser: { name: browser } } : undefined,
        tags,
        exception: values?.length ? { values } : undefined,
        message: values?.length ? undefined : FILTERED,
      }
      approvedEvents.add(scrubbed)
      return scrubbed
    } catch {
      return null
    }
  }

  return {
    dsn,
    enabled: sampleRate > 0,
    environment,
    release,
    sampleRate,
    // SDK v11 の既定では個人情報を収集する項目があるため、収集段階でも絞る。
    dataCollection: {
      userInfo: false,
      cookies: false,
      httpHeaders: {
        request: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
        response: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
      },
      httpBodies: [],
      urlQueryParams: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
      genAI: { inputs: false, outputs: false },
      databaseQueryData: false,
      queues: false,
      graphQL: { document: false, variables: false },
    },
    tracesSampleRate: 0,
    replaysSessionSampleRate: 0,
    replaysOnErrorSampleRate: 0,
    sendClientReports: false,
    integrations: (integrations: Integration[]) => [
      approvedEventsOnly,
      ...integrations.filter(({ name }) => !['BrowserSession', 'ProcessSession', 'Breadcrumbs'].includes(name)),
    ],
    beforeSendLog: () => null,
    beforeSendMetric: () => null,
    beforeSend,
    beforeBreadcrumb: (_breadcrumb: unknown) => null,
  }
}
