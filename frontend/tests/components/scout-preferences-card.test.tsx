/** @jest-environment jsdom */

import { fireEvent, render, screen } from '@testing-library/react'
import { ScoutPreferencesCard } from '@/components/profile/ScoutPreferencesCard'

jest.mock('@/lib/auth', () => ({
  authService: { getUserFetchHeaders: () => ({}) },
}))

const fetchMock = jest.fn<ReturnType<typeof fetch>, Parameters<typeof fetch>>()
const originalFetch = global.fetch
const preferences = {
  desired_industry_id: 8,
  desired_location: '東京都',
  note: '既存の希望条件',
  allow_scout_visibility: true,
}

function response(body: unknown, ok = true): Response {
  return { ok, json: async () => body } as Response
}

beforeEach(() => {
  fetchMock.mockReset()
  global.fetch = fetchMock
})

afterEach(() => {
  global.fetch = originalFetch
})

it.each(['HTTP エラー', '通信失敗'])('業界一覧が%sでも、公開を停止し希望勤務地を保存できる', async (failure) => {
  fetchMock.mockImplementation(async (url, init) => {
    if (url === '/api/bff/user/industries') {
      if (failure === '通信失敗') throw new Error('network failure')
      return response({}, false)
    }
    return init?.method === 'PUT' ? response({}) : response(preferences)
  })

  render(<ScoutPreferencesCard />)
  const visibility = await screen.findByRole('switch', { name: '企業に自分のプロフィール・分析結果を公開する' })
  expect(visibility).toBeChecked()
  expect(screen.getByRole('combobox', { name: '希望業界' })).toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByText('業界一覧を取得できませんでした。ほかの項目は保存できます。')).toBeInTheDocument()

  fireEvent.click(visibility)
  fireEvent.change(screen.getByRole('textbox', { name: '希望勤務地' }), { target: { value: '大阪府' } })
  fireEvent.click(screen.getByRole('button', { name: '保存' }))

  expect(await screen.findByRole('alert')).toHaveTextContent('保存しました')
  expect(fetchMock).toHaveBeenCalledWith('/api/bff/user/preferences', expect.objectContaining({
    method: 'PUT',
    body: JSON.stringify({ ...preferences, desired_location: '大阪府', allow_scout_visibility: false }),
  }))
})

it('希望条件が取得できない場合は再読み込みで設定を取得する', async () => {
  fetchMock
    .mockResolvedValueOnce(response({}, false))
    .mockResolvedValueOnce(response({ items: [] }))
    .mockResolvedValueOnce(response({ ...preferences, desired_industry_id: null }))
    .mockResolvedValueOnce(response({ items: [] }))

  render(<ScoutPreferencesCard />)
  expect(await screen.findByRole('alert')).toHaveTextContent('希望条件の取得に失敗しました')
  expect(screen.queryByRole('button', { name: '保存' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

  expect(await screen.findByRole('switch', { name: '企業に自分のプロフィール・分析結果を公開する' })).toBeChecked()
  expect(screen.getByRole('textbox', { name: '希望勤務地' })).toHaveValue('東京都')
})
