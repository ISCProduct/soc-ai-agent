/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import PageContent from '@/app/admin/interviews/[id]/page-content'

// SOCAIAGENT-916: 面接詳細の録画の再生・DL。
// 署名付き URL の取得は行ごとに非同期なので、後着の応答で別の生徒の録画に入れ替わらないこと、
// 取得中に別の行から二重に取りに行けないことを固定する。

jest.mock('next/navigation', () => ({ useRouter: () => ({ replace: jest.fn() }), useParams: () => ({ id: '5' }) }))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ is_admin: true }),
    getAdminFetchHeaders: () => ({ Authorization: 'Bearer admin' }),
  },
}))

const VIDEOS = [
  { id: 1, session_id: 5, user_id: 3, drive_file_id: 'a', drive_file_url: '', file_name: 'a.webm', file_size_bytes: 10, mime_type: 'video/webm', status: 'done', created_at: '2026-12-01T00:00:00Z' },
  { id: 2, session_id: 5, user_id: 3, drive_file_id: 'b', drive_file_url: '', file_name: 'b.webm', file_size_bytes: 10, mime_type: 'video/webm', status: 'done', created_at: '2026-12-01T00:00:00Z' },
]

type Pending = { url: string; resolve: (status: number, body: unknown) => Promise<void> }

/** 一覧はすぐ返し、URL 取得はテストから1件ずつ返せるようにする */
function setupFetch(): Pending[] {
  const pending: Pending[] = []
  global.fetch = jest.fn((input: RequestInfo | URL) => {
    const url = String(input)
    const reply = (status: number, body: unknown) => ({ ok: status < 400, status, text: async () => JSON.stringify(body) })
    if (url.endsWith('/videos')) return Promise.resolve(reply(200, { videos: VIDEOS }))
    return new Promise((resolve) => {
      pending.push({
        url,
        resolve: async (status, body) => {
          await act(async () => {
            resolve(reply(status, body))
          })
        },
      })
    })
  }) as unknown as typeof fetch
  return pending
}

function row(fileName: string) {
  return within(screen.getByText(fileName).closest('tr') as HTMLElement)
}

function videoSrc(): string | null {
  return document.querySelector('video')?.getAttribute('src') ?? null
}

afterEach(() => jest.restoreAllMocks())

test('URL の取得中は、全行の再生・DL を押せない（二重DL・割り込みの入口を塞ぐ）', async () => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: '再生' }))

  expect(row('b.webm').getByRole('button', { name: '再生' })).toBeDisabled()
  expect(row('b.webm').getByRole('button', { name: 'DL' })).toBeDisabled()
  expect(row('a.webm').getByRole('button', { name: 'DL' })).toBeDisabled()

  await pending[0].resolve(200, { url: 'https://s3.example/a' })
  expect(row('b.webm').getByRole('button', { name: '再生' })).toBeEnabled()
  expect(row('b.webm').getByRole('button', { name: 'DL' })).toBeEnabled()
})

test('A の取得中に B を押しても割り込めず、A の遅い応答のあとで別の生徒の録画に入れ替わらない', async () => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: '再生' }))
  fireEvent.click(row('b.webm').getByRole('button', { name: '再生' }))

  // B が先に返り、A が遅れて返る順（変更前はこの順で A が B を上書きしていた）
  for (const p of [...pending].reverse()) {
    await p.resolve(200, { url: p.url.includes('/videos/2/') ? 'https://s3.example/b' : 'https://s3.example/a' })
  }

  expect(pending).toHaveLength(1)
  expect(videoSrc()).toBe('https://s3.example/a')

  // A の再生が終われば B を押せて、B の録画に切り替わる
  fireEvent.click(row('b.webm').getByRole('button', { name: '再生' }))
  await pending[1].resolve(200, { url: 'https://s3.example/b' })
  expect(videoSrc()).toBe('https://s3.example/b')
})

test('DL は一時的な <a download> で保存し、画面遷移しない', async () => {
  const pending = setupFetch()
  const clicked: HTMLAnchorElement[] = []
  jest.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    clicked.push(this)
  })
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: 'DL' }))
  expect(pending[0].url).toContain('/videos/1/url?download=1')
  await pending[0].resolve(200, { url: 'https://s3.example/a?download' })

  expect(clicked).toHaveLength(1)
  expect(clicked[0].href).toBe('https://s3.example/a?download')
  expect(clicked[0].hasAttribute('download')).toBe(true)
  // 一時要素は片付ける
  expect(clicked[0].isConnected).toBe(false)
})

test('S3 未設定で DL できないときは、理由を画面に出す', async () => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: 'DL' }))
  await pending[0].resolve(503, { message: '録画の保存先が設定されていないため、ダウンロードできません' })

  expect(screen.getByRole('alert')).toHaveTextContent('録画の保存先が設定されていないため、ダウンロードできません')
})

test('再生中に署名付き URL が切れて読み込めなくなったら、押し直しを案内する', async () => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: '再生' }))
  await pending[0].resolve(200, { url: 'https://s3.example/a' })
  fireEvent.error(document.querySelector('video') as HTMLVideoElement)

  expect(screen.getByRole('alert')).toHaveTextContent(
    '再生用の URL の有効期限が切れたか、読み込めませんでした。もう一度「再生」を押してください',
  )
})

test.each([
  [403, 'school access denied', 'この学校の録画を見る権限がありません。'],
  [404, 'Video not found', '録画が見つかりませんでした。'],
  [422, 'Video is not available yet', '録画の準備がまだできていません。しばらくしてから再度お試しください。'],
  [500, 'Internal Server Error', '録画の URL を取得できませんでした。時間をおいて再度お試しください。'],
])('URL 取得が %i のときは Backend の英語でなく日本語で理由を出す', async (status, backendMessage, expected) => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')

  fireEvent.click(row('a.webm').getByRole('button', { name: '再生' }))
  await pending[0].resolve(status, { error: backendMessage })

  expect(screen.getByRole('alert')).toHaveTextContent(expected)
  expect(screen.getByRole('alert')).not.toHaveTextContent(backendMessage)
})

test('録画一覧が 403 のときも、Backend の英語でなく日本語で理由を出す', async () => {
  global.fetch = jest.fn(async () => ({
    ok: false,
    status: 403,
    text: async () => JSON.stringify({ error: 'school access denied' }),
  })) as unknown as typeof fetch
  render(<PageContent />)

  expect(await screen.findByRole('alert')).toHaveTextContent('この学校の録画を見る権限がありません。')
  expect(screen.getByRole('alert')).not.toHaveTextContent('school access denied')
})

test('DL を押したときは DL 側にだけ取得中の表示を出し、同じ行の「再生」はそのまま', async () => {
  const pending = setupFetch()
  render(<PageContent />)
  await screen.findByText('a.webm')
  const play = row('a.webm').getByRole('button', { name: '再生' })
  const dl = row('a.webm').getByRole('button', { name: 'DL' })

  fireEvent.click(dl)

  expect(within(dl).getByRole('progressbar')).toBeInTheDocument()
  expect(within(play).queryByRole('progressbar')).toBeNull()
  expect(play).toHaveTextContent('再生')
  expect(play).toBeDisabled()
  await pending[0].resolve(200, { url: 'https://s3.example/a?download' })
})
