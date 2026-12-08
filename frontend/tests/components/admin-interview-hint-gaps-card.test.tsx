/**
 * @jest-environment jsdom
 */
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { InterviewHintGapsCard } from '@/components/admin/InterviewHintGapsCard'

// 面接練習で面接傾向を出せなかった企業の一覧（管理者が企業情報を取りに行く）。

const GAPS = {
  gaps: [
    { id: 1, company_name: '登録済み株式会社', company_id: 7, position: 'エンジニア', miss_count: 2, last_seen_at: '2026-12-07T01:00:00Z' },
    { id: 2, company_name: '未登録株式会社', company_id: null, position: '', miss_count: 1, last_seen_at: '2026-12-06T01:00:00Z' },
  ],
}

function mockFetch(handler: (url: string, init?: RequestInit) => { status: number; body?: unknown }) {
  const fn = jest.fn(async (url: string, init?: RequestInit) => {
    const { status, body } = handler(url, init)
    return { ok: status < 400, status, json: async () => body ?? {} }
  })
  global.fetch = fn as unknown as typeof fetch
  return fn
}

afterEach(() => {
  jest.restoreAllMocks()
})

test('企業DBにある企業は情報取得ページへ、無い企業は登録へ案内する', async () => {
  mockFetch(() => ({ status: 200, body: GAPS }))
  render(<InterviewHintGapsCard adminEmail="admin@example.com" />)
  expect(await screen.findByText('登録済み株式会社')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '企業情報を取得' })).toHaveAttribute('href', '/admin/companies/7/info')
  expect(screen.getByRole('link', { name: '企業を登録' })).toHaveAttribute('href', '/admin/companies')
  expect(screen.getByText('2件')).toBeInTheDocument()
})

test('対応済みにすると一覧から消える', async () => {
  const fn = mockFetch((url, init) => (init?.method === 'PATCH' ? { status: 204 } : { status: 200, body: GAPS }))
  render(<InterviewHintGapsCard adminEmail="admin@example.com" />)
  fireEvent.click(await screen.findByRole('button', { name: '登録済み株式会社を対応済みにする' }))
  await waitFor(() => expect(screen.queryByText('登録済み株式会社')).not.toBeInTheDocument())
  expect(fn).toHaveBeenCalledWith('/api/admin/interview-hint-gaps/1/resolve', expect.objectContaining({ method: 'PATCH' }))
})

test('システム管理者以外（403）にはカードを出さない', async () => {
  mockFetch(() => ({ status: 403 }))
  const { container } = render(<InterviewHintGapsCard adminEmail="teacher@example.com" />)
  await waitFor(() => expect(container).toBeEmptyDOMElement())
})

test('一件も無ければその旨を出す', async () => {
  mockFetch(() => ({ status: 200, body: { gaps: [] } }))
  render(<InterviewHintGapsCard adminEmail="admin@example.com" />)
  expect(await screen.findByText('対応が必要な企業はありません。')).toBeInTheDocument()
})

test('管理者トークンの期限切れ（403）は、カードを消さずに再ログインを案内する', async () => {
  mockFetch(() => ({ status: 403, body: { message: '管理者トークンの有効期限が切れました。再ログインしてください。' } }))
  render(<InterviewHintGapsCard adminEmail="admin@example.com" />)
  expect(await screen.findByText('ログインの有効期限が切れています。再ログインしてください。')).toBeInTheDocument()
})
