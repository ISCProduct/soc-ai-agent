/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { SharedResumeDialog } from '@/components/resume-sharing/SharedResumeDialog'

jest.mock('@/lib/company/auth', () => ({ companyAuthService: { getAuthHeaders: () => ({}) } }))
jest.mock('next/dynamic', () => () => function MockPdf({ onError }: { onError: () => void }) {
  return <button onClick={onError}>PDF表示失敗</button>
})

const fetchMock = jest.fn()
beforeEach(() => { jest.resetAllMocks(); global.fetch = fetchMock })
function respond(status: number, body: unknown) {
  return { status, ok: status >= 200 && status < 300, json: async () => body }
}
const shared = { shared: true, url: '/api/company-portal/resume-pdf#test' }

it.each([
  [403, {}, 'この履歴書へのアクセス権がありません。'],
  [500, {}, '履歴書の共有状況を読み込めませんでした。'],
  [200, { shared: false, reason: 'revoked' }, '履歴書の共有は取り消されました。'],
  [200, { shared: false, reason: 'not_shared' }, '履歴書は共有されていません。'],
  [200, { shared: false }, '履歴書の共有状況を読み込めませんでした。'],
] satisfies [number, unknown, string][])('共有状況 %s を表示する', async (status, body, message) => {
  fetchMock.mockResolvedValue(respond(status, body))
  render(<SharedResumeDialog scope="students" id={3} onClose={jest.fn()} />)
  expect(await screen.findByText(message)).toBeInTheDocument()
})

it('PDF取得に失敗したら共有状況から再取得する', async () => {
  fetchMock.mockResolvedValue(respond(200, shared))
  render(<SharedResumeDialog scope="students" id={3} onClose={jest.fn()} />)
  fireEvent.click(await screen.findByRole('button', { name: 'PDF表示失敗' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('PDFを表示できませんでした')
  fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
  await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  expect(await screen.findByRole('button', { name: 'PDF表示失敗' })).toBeInTheDocument()
})
