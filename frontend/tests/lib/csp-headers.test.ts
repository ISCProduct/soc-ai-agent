/**
 * 本番CSPの `script-src` の検査。
 *
 * Live2D の Cubism Core は `WebAssembly.instantiateStreaming` を呼ぶため、
 * `'wasm-unsafe-eval'` が無いと本番でWebAssemblyのコンパイルがCSPに拒否され、
 * 面接官の初期化が失敗する（資産を正しく配送していても Avatar2D に落ちる）。
 * 開発モードは `'unsafe-eval'` で動いてしまうので、ローカルでは気づけない。
 *
 * 逆に面接ページ以外へ広げるのは余計な緩和なので、そちらは付かないことも見る。
 */

/** next.config.ts を NODE_ENV=production で読み直して headers() を得る。 */
async function headersFor(pathPrefix: string) {
  jest.resetModules()
  const prev = process.env.NODE_ENV
  // next.config.ts は読み込み時に isDev を決めるので、代入してから import する。
  Object.defineProperty(process.env, 'NODE_ENV', { value: 'production', configurable: true })
  try {
    const config = (await import('@/next.config')).default
    const entries = await config.headers!()
    const entry = entries.find((e) => e.source.startsWith(pathPrefix))
    if (!entry) throw new Error(`${pathPrefix} のヘッダ定義が無い`)
    return entry.headers
  } finally {
    Object.defineProperty(process.env, 'NODE_ENV', { value: prev, configurable: true })
  }
}

function csp(headers: { key: string; value: string }[]): string {
  const found = headers.filter((h) => h.key === 'Content-Security-Policy')
  // 2本あると後勝ちで効く・ブラウザによっては両方が適用されるので、1本であること自体を見る。
  expect(found).toHaveLength(1)
  return found[0].value
}

describe('本番の Content-Security-Policy', () => {
  it('面接ページは WebAssembly のコンパイルを許可する', async () => {
    expect(csp(await headersFor('/interview'))).toContain("'wasm-unsafe-eval'")
  })

  it('面接ページの img-src だけ blob: を許可する', async () => {
    const imgSrc = (value: string) => value.split(';').find((part) => part.trim().startsWith('img-src')) ?? ''
    expect(imgSrc(csp(await headersFor('/interview')))).toContain('blob:')
    expect(imgSrc(csp(await headersFor('/(.*)')))).not.toContain('blob:')
  })

  it('面接ページ以外には WebAssembly の許可を広げない', async () => {
    expect(csp(await headersFor('/(.*)'))).not.toContain("'wasm-unsafe-eval'")
  })

  it('WebAssembly を許可しても JavaScript の eval は許可しない', async () => {
    expect(csp(await headersFor('/interview'))).not.toContain("'unsafe-eval'")
  })

  it('面接ページはカメラ・マイクを許可したままにする', async () => {
    const permissions = (await headersFor('/interview')).filter((h) => h.key === 'Permissions-Policy')
    expect(permissions).toHaveLength(1)
    expect(permissions[0].value).toContain('camera=(self)')
    expect(permissions[0].value).toContain('microphone=(self)')
  })

  it.each(['/(.*)', '/interview'])('%s は base-uri / form-action / object-src を絞る', async (prefix) => {
    const value = csp(await headersFor(prefix))
    expect(value).toContain("base-uri 'self'")
    expect(value).toContain("form-action 'self'")
    expect(value).toContain("object-src 'none'")
  })

  it.each(['/(.*)', '/interview'])('%s はブラウザから使っていない外部 API への接続を許可しない', async (prefix) => {
    expect(csp(await headersFor(prefix))).not.toContain('api.openai.com')
  })
})

// 録画の再生は S3 の署名付き URL を <video> に入れる。media-src に無いとブラウザが拒否する（SOCAIAGENT-842）。
describe('録画を再生するための media-src', () => {
  const origin = 'https://bucket.s3.ap-northeast-1.amazonaws.com'
  afterEach(() => {
    delete process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN
  })

  function mediaSrc(value: string): string | undefined {
    return value.split('; ').find((d) => d.startsWith('media-src '))
  }

  it.each(['/(.*)', '/interview'])('%s は録画のバケットだけを media-src に足す', async (prefix) => {
    process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN = origin
    expect(mediaSrc(csp(await headersFor(prefix)))).toBe(`media-src 'self' blob: ${origin}`)
  })

  it.each(['/(.*)', '/interview'])('%s は変数が無ければ media-src を広げない', async (prefix) => {
    expect(mediaSrc(csp(await headersFor(prefix)))).toBe("media-src 'self' blob:")
  })
})

describe('Live2D の資産のキャッシュ', () => {
  it('面接のたびに問い合わせ直さないよう、キャッシュさせる', async () => {
    const cache = (await headersFor('/live2d')).find((h) => h.key === 'Cache-Control')
    expect(cache?.value).toMatch(/max-age=[1-9]\d*/)
  })
})

// ミドルウェアは全パスに掛かる。Next.js は通る本文を既定 10MB で切り詰めるため、
// 10MB を超える履歴書が壊れた multipart になって 400 になっていた（SOCAIAGENT-844）。Backend の上限 32MB に揃える
describe('ミドルウェアを通る本文の上限', () => {
  it('Backend の上限（32MB）と揃える', async () => {
    jest.resetModules()
    const config = (await import('@/next.config')).default
    expect(config.experimental?.proxyClientMaxBodySize).toBe('32mb')
  })
})
