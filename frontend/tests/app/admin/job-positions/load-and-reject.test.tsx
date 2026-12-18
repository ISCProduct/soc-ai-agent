/**
 * @jest-environment jsdom
 */
/**
 * 求人管理の一覧取得と却下。
 * 取得失敗を空の一覧と見せないこと、100件で切れていることを伝えて続きを読めること、
 * 却下が通信失敗や非 JSON で例外にならないことを確かめる。
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/job-positions/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({ restricted: false, schools: [] }),
}))

const originalFetch = global.fetch

function res(body: unknown, ok = true) {
  return { ok, status: ok ? 200 : 500, json: async () => body }
}

/** 非 JSON の応答（json() が例外）。ALB の HTML エラーページ相当 */
const htmlRes = (status = 502) => ({
  ok: false,
  status,
  json: async () => {
    throw new SyntaxError('Unexpected token <')
  },
})

const makePositions = (n: number, start = 1) =>
  Array.from({ length: n }, (_, i) => ({
    id: start + i,
    company_id: 10,
    title: `求人${start + i}`,
    data_status: 'draft' as const,
    company: { id: 10, name: 'A社', data_status: 'published' },
  }))

function mockFetch(handler: (url: string) => unknown) {
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => handler(String(input)))
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

const listUrls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls
    .map((c) => String(c[0]))
    .filter((url) => url.startsWith('/api/admin/job-positions?'))

/** 状態チップ（div role=button）ではなく、求人カードの却下ボタンを押す */
async function clickReject() {
  await screen.findByText('求人1')
  const buttons = await screen.findAllByRole('button', { name: '却下' })
  const action = buttons.find((el) => el.tagName === 'BUTTON')
  if (!action) throw new Error('求人カードの却下ボタンがありません')
  fireEvent.click(action)
}

describe('求人管理 一覧の取得と却下', () => {
  // 100件・150件のカード描画は、全体実行の負荷で既定の 5 秒を超える
  jest.setTimeout(60000)

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('一覧の取得失敗でエラーを出し、「求人がありません」は出さない', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ error: '取得できません' }, false)
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByText('取得できません')).toBeInTheDocument()
    expect(screen.queryByText('該当する求人がありません。')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
  })

  it('通信失敗でもエラー', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) throw new TypeError('Failed to fetch')
      return res({})
    })
    render(<PageContent />)
    expect(
      await screen.findByText('求人の取得に失敗しました。通信状況を確かめて、もう一度お試しください'),
    ).toBeInTheDocument()
    expect(screen.queryByText('該当する求人がありません。')).not.toBeInTheDocument()
  })

  it('非 JSON の応答でもエラー', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return htmlRes()
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByText('求人の取得に失敗しました')).toBeInTheDocument()
    expect(screen.queryByText('該当する求人がありません。')).not.toBeInTheDocument()
  })

  it('取得中は読み込み表示', async () => {
    let resolveList: (value: ReturnType<typeof res>) => void = () => {}
    const pending = new Promise<ReturnType<typeof res>>((resolve) => {
      resolveList = resolve
    })
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return pending
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByRole('status', { name: '求人を読み込み中' })).toBeInTheDocument()
    expect(screen.queryByText('該当する求人がありません。')).not.toBeInTheDocument()
    await act(async () => {
      resolveList(res({ positions: [] }))
      await pending
    })
  })

  it('成功して 0 件なら空の文言', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: [] })
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByText('該当する求人がありません。')).toBeInTheDocument()
  })

  it('100 件で「さらに読み込む」が出る', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(100), has_more: true })
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByText('新しい順に 100 件だけ表示しています。')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'さらに読み込む' })).toBeInTheDocument()
    expect(screen.getByText('求人一覧 (100件・一部のみ表示)')).toBeInTheDocument()
  })

  it('99 件では出ない', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(99), has_more: false })
      return res({})
    })
    render(<PageContent />)
    expect(await screen.findByText('求人99')).toBeInTheDocument()
    expect(screen.queryByText(/新しい順に/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'さらに読み込む' })).not.toBeInTheDocument()
    expect(screen.getByText('求人一覧 (99件)')).toBeInTheDocument()
  })

  it('押すと offset=100 で続きを足す', async () => {
    const fetchMock = mockFetch((url) => {
      if (url.includes('offset=100')) return res({ positions: makePositions(50, 101), has_more: false })
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(100), has_more: true })
      return res({})
    })
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'さらに読み込む' }))
    await waitFor(() => {
      expect(listUrls(fetchMock)).toContain('/api/admin/job-positions?limit=100&offset=100')
    })
    expect(await screen.findByText('求人150')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'さらに読み込む' })).not.toBeInTheDocument()
    })
    expect(screen.getByText('求人一覧 (150件)')).toBeInTheDocument()
  })

  it('続きの取得に失敗したら offset を進めない', async () => {
    let listCount = 0
    const fetchMock = mockFetch((url) => {
      if (!url.startsWith('/api/admin/job-positions?')) return res({})
      listCount += 1
      if (listCount === 1) return res({ positions: makePositions(100), has_more: true })
      if (listCount === 2) return res({ error: '続きを取得できません' }, false)
      return res({ positions: makePositions(50, 101), has_more: false })
    })
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'さらに読み込む' }))
    expect(await screen.findByText('続きを取得できません')).toBeInTheDocument()
    expect(screen.getByText('求人100')).toBeInTheDocument()
    expect(screen.queryByText('求人101')).not.toBeInTheDocument()
    // 再試行で loadState が ready に戻る前に絞る。続きの失敗で error のままだと空の文言が出ない
    fireEvent.click(screen.getByRole('button', { name: '公開' }))
    expect(screen.getByText('該当する求人がありません。')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'さらに読み込む' })).not.toBeDisabled()
    })
    fireEvent.click(screen.getByRole('button', { name: 'さらに読み込む' }))
    await waitFor(() => {
      expect(listUrls(fetchMock).filter((url) => url.includes('offset=100'))).toHaveLength(2)
    })
  })

  it('却下の通信失敗で例外にならない', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(1) })
      if (url.endsWith('/reject')) throw new TypeError('Failed to fetch')
      return res({})
    })
    render(<PageContent />)
    await clickReject()
    expect(
      await screen.findByText('却下に失敗しました。通信状況を確かめて、もう一度お試しください'),
    ).toBeInTheDocument()
  })

  it('却下の非 JSON 応答で例外にならない', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(1) })
      if (url.endsWith('/reject')) return htmlRes(500)
      return res({})
    })
    render(<PageContent />)
    await clickReject()
    expect(await screen.findByText('却下に失敗しました')).toBeInTheDocument()
  })

  it('却下のエラー本文を出す', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(1) })
      if (url.endsWith('/reject')) return res({ error: 'x' }, false)
      return res({})
    })
    render(<PageContent />)
    await clickReject()
    expect(await screen.findByText('x')).toBeInTheDocument()
  })

  it('却下に成功したら一覧を取得し直す', async () => {
    const fetchMock = mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions?')) return res({ positions: makePositions(1) })
      if (url.endsWith('/reject')) return res({})
      return res({})
    })
    render(<PageContent />)
    await clickReject()
    await waitFor(() => {
      expect(listUrls(fetchMock)).toHaveLength(2)
    })
    expect(listUrls(fetchMock).every((url) => url.includes('limit=100') && url.includes('offset=0'))).toBe(true)
  })
})
