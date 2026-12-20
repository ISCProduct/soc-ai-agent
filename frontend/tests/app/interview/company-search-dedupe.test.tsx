/**
 * @jest-environment jsdom
 */
import { StrictMode, useState, type ReactNode } from 'react'
import { act, renderHook } from '@testing-library/react'
import { useInterviewCompanySearch } from '@/app/interview/hooks/useInterviewCompanySearch'
import { useInterviewCompanySelection } from '@/app/interview/hooks/useInterviewCompanySelection'
import type { InterviewCompany } from '@/app/interview/types'

// SOCAIAGENT-1032: 面接画面で同じ検索語の /api/companies を1回だけ呼ぶ。
// 一覧の取得・開始直前の名前解決が同じ取得を共有する。

const registered = { id: 7, name: '株式会社テスト', industry: 'IT' }

const originalFetch = global.fetch
const fetchMock = jest.fn()

function nameOf(url: unknown): string | null {
  return new URL(String(url), 'http://localhost').searchParams.get('name')
}

function callsFor(term: string): number {
  return fetchMock.mock.calls.filter(([url]) => String(url).includes('/api/companies') && nameOf(url) === term).length
}

function okList(companies: InterviewCompany[]) {
  return { ok: true, json: async () => ({ companies }) }
}

// 名前つきの一覧だけ companies を返す。初回（検索語なし）の一覧は空にして、
// 入力した時点で一覧から解決されてしまい、開始直前の解決が走らない形を避ける。
function respondWith(companies: InterviewCompany[]) {
  fetchMock.mockImplementation(async (url: unknown) => okList(nameOf(url) === null ? [] : companies))
}

function useHarness(onStartInterview: () => void) {
  const search = useInterviewCompanySearch(false)
  const [interviewCompany, setInterviewCompany] = useState<InterviewCompany | null>(null)
  const selection = useInterviewCompanySelection({
    companySourceTab: search.companySourceTab,
    setCompanySourceTab: search.setCompanySourceTab,
    companySearch: search.companySearch,
    setCompanySearch: search.setCompanySearch,
    allCompanies: search.allCompanies,
    setAllCompanies: search.setAllCompanies,
    setWebSearchResults: search.setWebSearchResults,
    interviewCompany,
    setInterviewCompany,
    onStartInterview,
    loadCompanies: search.loadCompanies,
  })
  return { search, selection, interviewCompany }
}

async function renderHarness(wrapper?: ({ children }: { children: ReactNode }) => ReactNode) {
  const onStart = jest.fn()
  const view = renderHook(() => useHarness(onStart), { wrapper })
  // 初回の一覧（検索語なし）を読み終える
  await act(async () => { await jest.advanceTimersByTimeAsync(0) })
  return { ...view, onStart }
}

function enter(view: Awaited<ReturnType<typeof renderHarness>>, value: string) {
  act(() => view.result.current.selection.changeSearch(value))
}

async function waitDebounce() {
  await act(async () => { await jest.advanceTimersByTimeAsync(400) })
}

async function start(view: Awaited<ReturnType<typeof renderHarness>>) {
  await act(async () => { await view.result.current.selection.handleStartInterview() })
}

beforeEach(() => {
  jest.useFakeTimers()
  fetchMock.mockReset()
  global.fetch = fetchMock
})

afterEach(() => {
  jest.useRealTimers()
  global.fetch = originalFetch
})

it('入力→デバウンス→開始で、同じ語の /api/companies は1回。完全一致は登録企業として解決する', async () => {
  respondWith([registered])
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await waitDebounce()
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.interviewCompany).toEqual(registered)
  expect(view.onStart).toHaveBeenCalledTimes(1)
})

it('デバウンス前に開始しても、あとから来る一覧の取得と共有して1回', async () => {
  respondWith([registered])
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await start(view)
  await waitDebounce()

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.interviewCompany).toEqual(registered)
})

it('完全一致が無ければ id=0 のまま（今と同じ）で、呼び出しは1回', async () => {
  respondWith([{ id: 9, name: '株式会社テスト工業' }])
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await waitDebounce()
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.interviewCompany).toEqual({ id: 0, name: '株式会社テスト' })
})

it('StrictMode（開発時の二重実行）でも同じ語は1回', async () => {
  respondWith([registered])
  const view = await renderHarness(({ children }) => <StrictMode>{children}</StrictMode>)

  enter(view, '株式会社テスト')
  await waitDebounce()
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(1)
  // 初回（検索語なし）の一覧も、開発時の二重実行で2回にならない
  expect(fetchMock.mock.calls.filter(([url]) => nameOf(url) === null)).toHaveLength(1)
  expect(view.result.current.interviewCompany).toEqual(registered)
})

it('前後に空白がある入力でも、一覧と開始直前の解決は同じ取得を共有する', async () => {
  respondWith([{ id: 9, name: '株式会社テスト工業' }])
  const view = await renderHarness()

  enter(view, '株式会社テスト ')
  await waitDebounce()
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(fetchMock.mock.calls.filter(([url]) => nameOf(url) !== null)).toHaveLength(1)
})

it('一覧の取得が応答待ちの間に開始しても1回で、応答後に登録企業として解決する', async () => {
  let release: () => void = () => {}
  fetchMock.mockImplementation((url: unknown) => {
    if (nameOf(url) === null) return Promise.resolve(okList([]))
    return new Promise((resolve) => { release = () => resolve(okList([registered])) })
  })
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await waitDebounce()
  let started: Promise<void> = Promise.resolve()
  act(() => { started = view.result.current.selection.handleStartInterview() })
  await act(async () => {
    release()
    await started
  })

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.interviewCompany).toEqual(registered)
  expect(view.onStart).toHaveBeenCalledTimes(1)
})

it('古い語の取得があとから失敗しても、新しい語の取得は捨てない', async () => {
  let failOld: () => void = () => {}
  fetchMock.mockImplementation((url: unknown) => {
    const name = nameOf(url)
    if (name === '株式会社') {
      return new Promise((resolve) => { failOld = () => resolve({ ok: false, json: async () => ({}) }) })
    }
    return Promise.resolve(okList(name === null ? [] : [{ id: 9, name: '株式会社テスト工業' }]))
  })
  const view = await renderHarness()

  enter(view, '株式会社')
  await waitDebounce()
  enter(view, '株式会社テスト')
  await waitDebounce()
  await act(async () => {
    failOld()
    await jest.advanceTimersByTimeAsync(0)
  })
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.interviewCompany).toEqual({ id: 0, name: '株式会社テスト' })
})

it('語を変えたら新しい語で1回ずつ取る', async () => {
  respondWith([registered])
  const view = await renderHarness()

  enter(view, '株式会社')
  await waitDebounce()
  enter(view, '株式会社テスト')
  await waitDebounce()
  await start(view)

  expect(callsFor('株式会社')).toBe(1)
  expect(callsFor('株式会社テスト')).toBe(1)
})

it('取得に失敗したあと、再試行では取り直す', async () => {
  fetchMock.mockImplementation(async () => ({ ok: false, json: async () => ({}) }))
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await waitDebounce()
  expect(view.result.current.search.companiesLoadError).toBe('企業一覧の取得に失敗しました')
  expect(callsFor('株式会社テスト')).toBe(1)

  respondWith([registered])
  act(() => view.result.current.search.retryCompaniesLoad())
  await waitDebounce()

  expect(callsFor('株式会社テスト')).toBe(2)
  expect(view.result.current.search.allCompanies).toEqual([registered])
  expect(view.result.current.interviewCompany).toEqual(registered)
})

it('取得に失敗したあと開始すると、取り直して解決する', async () => {
  fetchMock.mockImplementation(async () => ({ ok: false, json: async () => ({}) }))
  const view = await renderHarness()

  enter(view, '株式会社テスト')
  await waitDebounce()
  respondWith([registered])
  await start(view)

  expect(callsFor('株式会社テスト')).toBe(2)
  expect(view.result.current.interviewCompany).toEqual(registered)
})

it('WEB検索の結果を選んで登録企業タブへ戻っても、同じ語は1回', async () => {
  respondWith([registered])
  const view = await renderHarness()

  act(() => view.result.current.selection.changeSource('web'))
  await act(async () => {
    view.result.current.selection.selectWebCompany({ name: '株式会社テスト', description: 'WEBの説明' })
    await jest.advanceTimersByTimeAsync(0)
  })
  expect(view.result.current.interviewCompany).toEqual({ ...registered, description: 'WEBの説明' })

  act(() => view.result.current.selection.changeSource('db'))
  await waitDebounce()

  expect(callsFor('株式会社テスト')).toBe(1)
  expect(view.result.current.search.allCompanies).toEqual([registered])
})
