/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import CompanyRelationGraph from '@/components/admin/CompanyRelationGraph'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

const originalFetch = global.fetch

afterEach(() => {
  global.fetch = originalFetch
})

test('相関図を取得できない理由を表示し、保存済みデータがないとは表示しない', async () => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: false,
    status: 403,
    text: async () => JSON.stringify({ error: 'この企業の関連情報は閲覧できません' }),
  })

  render(<CompanyRelationGraph companyId={7} />)

  expect(await screen.findByRole('alert')).toHaveTextContent('この企業の関連情報は閲覧できません')
  expect(screen.queryByText(/保存済みの関係データがありません/)).not.toBeInTheDocument()
  expect(global.fetch).toHaveBeenCalledWith('/api/admin/companies/7/relation-graph', { headers: {} })
})

test('プロキシがJSONに包んだHTMLはエラー文言に使わない', async () => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: false,
    status: 500,
    text: async () => JSON.stringify({ error: '<html><body>Upstream error</body></html>' }),
  })

  render(<CompanyRelationGraph companyId={7} />)

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent('相関図データの取得に失敗しました')
  expect(alert).not.toHaveTextContent('Upstream error')
})
