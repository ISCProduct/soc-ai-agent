/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ResumeConsentDialog } from '@/components/resume-sharing/ResumeConsentDialog'
import { resumeSharing } from '@/lib/resume-sharing'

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
  expect(await screen.findByRole('alert')).toHaveTextContent('応募は完了しました。履歴書の共有に失敗しました。')
  fireEvent.click(screen.getByRole('button', { name: '共有を再試行' }))
  await waitFor(() => expect(close).toHaveBeenCalled())
  expect(submit).toHaveBeenCalledTimes(1)
  expect(resumeSharing.create).toHaveBeenNthCalledWith(1, context, 4)
  expect(resumeSharing.create).toHaveBeenNthCalledWith(2, context, 4)
})
