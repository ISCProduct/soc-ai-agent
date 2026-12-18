/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import { ScoutPreferencesCard } from '@/components/profile/ScoutPreferencesCard'

jest.mock('@/lib/auth', () => ({
  authService: { getUserFetchHeaders: () => ({}) },
}))

const industryError = '業種の一覧を読み込めませんでした。通信状態を確認して、もう一度お試しください。'
const originalFetch = global.fetch

function response(body: unknown, ok = true): Response {
  return { ok, json: async () => body } as Response
}

function mockRequests(loadIndustries: () => Promise<Response>, industryId: number | null = 42) {
  const save = jest.fn((_body: unknown) => response({}))
  global.fetch = jest.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (input === '/api/bff/user/industries') return loadIndustries()
    if (input === '/api/bff/user/preferences' && init?.method === 'PUT') {
      return save(JSON.parse(String(init.body)))
    }
    if (input === '/api/bff/user/preferences') {
      return response({
        desired_industry_id: industryId,
        desired_location: '東京都',
        note: 'チーム開発を希望',
        allow_scout_visibility: true,
      })
    }
    throw new Error(`Unexpected request: ${input}`)
  })
  return save
}

afterEach(() => {
  global.fetch = originalFetch
})

it.each([
  ['HTTP 500', async () => response({ items: [] }, false)],
  ['通信エラー', async () => { throw new TypeError('Failed to fetch') }],
])('%s では業種の取得失敗を表示し、保存済みの業種を保って他の項目を保存できる', async (_name, loadIndustries) => {
  const save = mockRequests(loadIndustries)
  render(<ScoutPreferencesCard />)

  expect(await screen.findByRole('alert')).toHaveTextContent(industryError)
  expect(screen.getByRole('combobox', { name: /^希望業界/ })).toHaveAttribute('aria-disabled', 'true')
  const location = screen.getByRole('textbox', { name: '希望勤務地' })
  const note = screen.getByRole('textbox', { name: '自己PR・希望条件の補足' })
  const visibility = screen.getByLabelText('企業に自分のプロフィール・分析結果を公開する')
  expect(location).toHaveValue('東京都')
  expect(note).toHaveValue('チーム開発を希望')
  expect(visibility).toBeChecked()

  fireEvent.change(location, { target: { value: '神奈川県' } })
  fireEvent.change(note, { target: { value: 'Web開発を希望' } })
  fireEvent.click(visibility)
  fireEvent.click(screen.getByRole('button', { name: '保存' }))

  expect(await screen.findByText('保存しました')).toBeInTheDocument()
  expect(screen.getByText(industryError)).toBeInTheDocument()
  expect(save).toHaveBeenCalledWith({
    desired_industry_id: 42,
    desired_location: '神奈川県',
    note: 'Web開発を希望',
    allow_scout_visibility: false,
  })
})

it('業種一覧の応答を待たずに他の項目を表示し、取得成功の0件はエラーにしない', async () => {
  let finishIndustries!: (result: Response) => void
  const pending = new Promise<Response>((resolve) => { finishIndustries = resolve })
  mockRequests(() => pending, null)
  render(<ScoutPreferencesCard />)

  expect(await screen.findByRole('textbox', { name: '希望勤務地' })).toHaveValue('東京都')
  expect(screen.getByRole('combobox', { name: '希望業界' })).toHaveAttribute('aria-disabled', 'true')
  await act(async () => { finishIndustries(response({ items: [] })) })

  const industry = screen.getByRole('combobox', { name: '希望業界' })
  expect(industry).not.toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByText('選択できる業種はありません。')).toBeInTheDocument()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  fireEvent.mouseDown(industry)
  expect(await screen.findByRole('option', { name: '指定なし' })).toBeInTheDocument()
})

it('業種一覧の再読み込み中も希望条件の編集を保ち、再取得した業種を選んで保存できる', async () => {
  let finishIndustries!: (result: Response) => void
  const pending = new Promise<Response>((resolve) => { finishIndustries = resolve })
  const loadIndustries = jest.fn(() => pending)
    .mockResolvedValueOnce(response({ items: [] }, false))
  const save = mockRequests(loadIndustries)
  render(<ScoutPreferencesCard />)

  const retry = await screen.findByRole('button', { name: '再読み込み' })
  const industry = screen.getByRole('combobox', { name: /^希望業界/ })
  const location = screen.getByRole('textbox', { name: '希望勤務地' })
  const note = screen.getByRole('textbox', { name: '自己PR・希望条件の補足' })
  const visibility = screen.getByLabelText('企業に自分のプロフィール・分析結果を公開する')
  fireEvent.change(location, { target: { value: '神奈川県' } })
  fireEvent.change(note, { target: { value: 'Web開発を希望' } })
  fireEvent.click(visibility)

  fireEvent.click(retry)

  expect(loadIndustries).toHaveBeenCalledTimes(2)
  expect(global.fetch).toHaveBeenCalledTimes(3)
  expect(save).not.toHaveBeenCalled()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(screen.getByText('業種の一覧を読み込み中…')).toBeInTheDocument()
  expect(industry).toHaveAttribute('aria-disabled', 'true')
  expect(location).toBeEnabled()
  expect(note).toBeEnabled()
  expect(visibility).toBeEnabled()

  await act(async () => {
    finishIndustries(response({ items: [
      { id: 42, name: '製造', level: 0 },
      { id: 7, name: '情報通信', level: 0 },
    ] }))
  })

  expect(industry).not.toHaveAttribute('aria-disabled', 'true')
  expect(industry).toHaveTextContent('製造')
  expect(location).toHaveValue('神奈川県')
  expect(note).toHaveValue('Web開発を希望')
  expect(visibility).not.toBeChecked()
  fireEvent.mouseDown(industry)
  fireEvent.click(await screen.findByRole('option', { name: '情報通信' }))
  fireEvent.click(screen.getByRole('button', { name: '保存' }))

  expect(await screen.findByText('保存しました')).toBeInTheDocument()
  expect(save).toHaveBeenCalledWith({
    desired_industry_id: 7,
    desired_location: '神奈川県',
    note: 'Web開発を希望',
    allow_scout_visibility: false,
  })
})

it('取得した業種から選んで保存できる', async () => {
  const save = mockRequests(async () => response({ items: [{ id: 7, name: '情報通信', level: 0 }] }), null)
  render(<ScoutPreferencesCard />)

  fireEvent.mouseDown(await screen.findByRole('combobox', { name: '希望業界' }))
  fireEvent.click(await screen.findByRole('option', { name: '情報通信' }))
  fireEvent.click(screen.getByRole('button', { name: '保存' }))

  expect(await screen.findByText('保存しました')).toBeInTheDocument()
  expect(save).toHaveBeenCalledWith(expect.objectContaining({ desired_industry_id: 7 }))
})

it('希望条件が取得できない場合は再読み込みで設定を取得する', async () => {
  let preferenceRequests = 0
  global.fetch = jest.fn(async (input: RequestInfo | URL) => {
    if (input === '/api/bff/user/industries') return response({ items: [] })
    if (input === '/api/bff/user/preferences') {
      preferenceRequests += 1
      if (preferenceRequests === 1) return response({}, false)
      return response({
        desired_industry_id: null,
        desired_location: '東京都',
        note: 'チーム開発を希望',
        allow_scout_visibility: true,
      })
    }
    throw new Error(`Unexpected request: ${input}`)
  })

  render(<ScoutPreferencesCard />)
  expect(await screen.findByRole('alert')).toHaveTextContent('希望条件の取得に失敗しました')
  expect(screen.queryByRole('button', { name: '保存' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

  expect(await screen.findByRole('switch', { name: '企業に自分のプロフィール・分析結果を公開する' })).toBeChecked()
  expect(screen.getByRole('textbox', { name: '希望勤務地' })).toHaveValue('東京都')
})
