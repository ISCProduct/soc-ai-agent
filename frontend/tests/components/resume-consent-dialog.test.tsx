/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ResumeConsentDialog } from '@/components/resume-sharing/ResumeConsentDialog'
import { resumeSharing } from '@/lib/resume-sharing'
import { UserFacingApiError } from '@/lib/user-facing-error'

jest.mock('@/lib/resume-sharing', () => ({
  resumeSharing: { documents: jest.fn(), create: jest.fn() },
}))

const context = { company_id: 2, application_id: 3 }

beforeEach(() => {
  jest.resetAllMocks()
  jest.mocked(resumeSharing.documents).mockResolvedValue([
    { id: 4, filename: '旧版.pdf', created_at: '2026-12-10T00:00:00Z' },
    { id: 5, filename: '新版.pdf', created_at: '2026-12-11T00:00:00Z' },
  ])
})

it('同意しなければ応募だけを送信する', async () => {
  const submit = jest.fn().mockResolvedValue(context)
  const close = jest.fn()
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={submit} onClose={close} />)
  expect(await screen.findByRole('combobox', { name: '共有する履歴書（任意）' })).toHaveTextContent('共有しない')
  fireEvent.click(screen.getByRole('button', { name: '応募する' }))
  await waitFor(() => expect(close).toHaveBeenCalled())
  expect(submit).toHaveBeenCalledTimes(1)
  expect(resumeSharing.create).not.toHaveBeenCalled()
})

it('選んだ版の共有だけを再試行し、応募は二重に送らない', async () => {
  const submit = jest.fn().mockResolvedValue(context)
  const close = jest.fn()
  jest.mocked(resumeSharing.create).mockRejectedValueOnce(new Error('通信失敗')).mockResolvedValueOnce({})
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={submit} onClose={close} />)
  fireEvent.mouseDown(await screen.findByRole('combobox', { name: '共有する履歴書（任意）' }))
  fireEvent.click(await screen.findByRole('option', { name: /旧版.pdf/ }))
  fireEvent.click(screen.getByRole('button', { name: '応募する' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('応募は完了しました。履歴書はまだ共有されていません。')
  fireEvent.click(screen.getByRole('button', { name: '共有を再試行' }))
  await waitFor(() => expect(close).toHaveBeenCalled())
  expect(submit).toHaveBeenCalledTimes(1)
  expect(resumeSharing.create).toHaveBeenNthCalledWith(1, context, 4)
  expect(resumeSharing.create).toHaveBeenNthCalledWith(2, context, 4)
})

async function shareFirstDocument() {
  fireEvent.mouseDown(await screen.findByRole('combobox', { name: '共有する履歴書（任意）' }))
  fireEvent.click(await screen.findByRole('option', { name: /旧版.pdf/ }))
  fireEvent.click(screen.getByRole('button', { name: '応募する' }))
}

it('選択肢はファイル名と日時（分まで）で、内部の番号は出さない', async () => {
  jest.mocked(resumeSharing.documents).mockResolvedValue([
    { id: 4, filename: '旧版.pdf', created_at: '2026-12-10T00:00:00Z' },
    { id: 5, filename: '', created_at: '2026-12-11T00:00:00Z' },
  ])
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={jest.fn()} onClose={jest.fn()} />)
  fireEvent.mouseDown(await screen.findByRole('combobox', { name: '共有する履歴書（任意）' }))
  const options = await screen.findAllByRole('option')
  expect(options[1].textContent).toMatch(/^旧版\.pdf（\d{4}\/\d{2}\/\d{2} \d{2}:\d{2}）$/)
  expect(options[2].textContent).toMatch(/^履歴書PDF（\d{4}\/\d{2}\/\d{2} \d{2}:\d{2}）$/)
  for (const option of options) expect(option).not.toHaveTextContent('版 ')
})

it('共有できるPDFが0件なら、新しいタブで /resume を開くリンクを出す', async () => {
  jest.mocked(resumeSharing.documents).mockResolvedValue([])
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={jest.fn()} onClose={jest.fn()} />)
  expect(await screen.findByText('共有できる履歴書PDFがありません。共有せずに進めることもできます。')).toBeInTheDocument()
  const link = screen.getByRole('link', { name: /履歴書PDFを用意する/ })
  expect(link).toHaveAttribute('href', '/resume')
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'))
  expect(link).toHaveTextContent('新しいタブ')
})

it('共有の通信が失敗したら、応募は完了・共有は未完了・再試行の案内を日本語で出す', async () => {
  jest.mocked(resumeSharing.create).mockRejectedValueOnce(new TypeError('Failed to fetch'))
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={jest.fn().mockResolvedValue(context)} onClose={jest.fn()} />)
  await shareFirstDocument()
  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent('応募は完了しました。履歴書はまだ共有されていません。通信できませんでした。「共有を再試行」を押すと共有だけをやり直します。')
  expect(alert).not.toHaveTextContent('Failed to fetch')
  expect(screen.getByRole('button', { name: '共有を再試行' })).toBeInTheDocument()
})

it('共有で Backend が返した理由はそのまま出す', async () => {
  jest.mocked(resumeSharing.create).mockRejectedValueOnce(new UserFacingApiError('この企業には共有できません', 403))
  render(<ResumeConsentDialog company="テスト企業" action="承諾" onSubmit={jest.fn().mockResolvedValue(context)} onClose={jest.fn()} />)
  fireEvent.mouseDown(await screen.findByRole('combobox', { name: '共有する履歴書（任意）' }))
  fireEvent.click(await screen.findByRole('option', { name: /旧版.pdf/ }))
  fireEvent.click(screen.getByRole('button', { name: '承諾する' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('承諾は完了しました。履歴書はまだ共有されていません。この企業には共有できません。「共有を再試行」を押すと共有だけをやり直します。')
})

it.each([
  ['TypeError そのもの', new TypeError('Failed to fetch')],
  ['呼び出し元が包んだ TypeError', new Error('Failed to fetch', { cause: new TypeError('Failed to fetch') })],
])('応募そのものが通信で失敗したら日本語で案内する（%s）', async (_, failure) => {
  render(<ResumeConsentDialog company="テスト企業" action="応募" onSubmit={jest.fn().mockRejectedValue(failure)} onClose={jest.fn()} />)
  await screen.findByRole('combobox', { name: '共有する履歴書（任意）' })
  fireEvent.click(screen.getByRole('button', { name: '応募する' }))
  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent('応募できませんでした。通信状態を確認して、もう一度お試しください。')
  expect(alert).not.toHaveTextContent('Failed to fetch')
})
