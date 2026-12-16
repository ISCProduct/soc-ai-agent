/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import CompanyRelationGraph from '@/components/admin/CompanyRelationGraph'
import { GATEWAY_USER_MESSAGE } from '@/lib/user-facing-error'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

const originalFetch = global.fetch

afterEach(() => {
  global.fetch = originalFetch
})

test.each([
  ['この企業の関連情報は閲覧できません', 'この企業の関連情報は閲覧できません'],
  ['Forbidden', '相関図を閲覧する権限がありません。担当の管理者に確認してください。'],
])('相関図を取得できない理由を表示し、保存済みデータがないとは表示しない (%s)', async (reason, message) => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: false,
    status: 403,
    text: async () => JSON.stringify({ error: reason }),
  })

  render(<CompanyRelationGraph companyId={7} />)

  expect(await screen.findByRole('alert')).toHaveTextContent(message)
  expect(screen.queryByText(/保存済みの関係データがありません/)).not.toBeInTheDocument()
  expect(global.fetch).toHaveBeenCalledWith('/api/admin/companies/7/relation-graph', expect.objectContaining({ headers: {} }))
})

test('プロキシがJSONに包んだ403のHTMLは接続障害として案内する', async () => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: false,
    status: 403,
    text: async () => JSON.stringify({ error: '<h1 class="error">Upstream error</h1>' }),
  })

  render(<CompanyRelationGraph companyId={7} />)

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(GATEWAY_USER_MESSAGE)
  expect(alert).not.toHaveTextContent('Upstream error')
})
