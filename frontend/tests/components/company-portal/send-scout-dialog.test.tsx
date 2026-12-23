/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { SendScoutDialog } from '@/components/company-portal/SendScoutDialog'
import { companyScoutService } from '@/lib/company/scouts'
import { companyJobService } from '@/lib/company/jobs'

jest.mock('@/lib/company/scouts', () => ({
  interpolateScoutBody: (body: string) => body,
  companyScoutService: {
    listTemplates: jest.fn(),
    cooldown: jest.fn(),
    send: jest.fn(),
  },
}))

jest.mock('@/lib/company/profile', () => ({
  companyProfileService: { get: jest.fn(async () => ({ name: 'デモ株式会社' })) },
}))

jest.mock('@/lib/company/jobs', () => ({
  isPublished: (j: { data_status: string; is_active: boolean }) => j.data_status === 'published' && j.is_active,
  companyJobService: { list: jest.fn() },
}))

const send = companyScoutService.send as jest.Mock
const listJobs = companyJobService.list as jest.Mock

function renderDialog() {
  return render(<SendScoutDialog open userId={9} studentName="学生" onClose={() => {}} />)
}

// 読み込みが終わって送信ボタンが押せるようになるまで待つ
async function sendButton() {
  const button = await screen.findByRole('button', { name: 'スカウトを送る' })
  await waitFor(() => expect(button).toBeEnabled())
  return button
}

describe('スカウト送信ダイアログの求人選択（SOCAIAGENT-1045）', () => {
  beforeEach(() => {
    ;(companyScoutService.listTemplates as jest.Mock).mockResolvedValue({
      items: [{ id: 1, title: '案内', body: '本文', created_at: '', updated_at: '' }],
    })
    ;(companyScoutService.cooldown as jest.Mock).mockResolvedValue({ user_id: 9, remaining_ms: 0, blocked: false })
    send.mockReset()
    send.mockResolvedValue({})
    listJobs.mockReset()
    listJobs.mockResolvedValue({
      companyPublished: true,
      jobs: [
        { id: 10, title: 'Webエンジニア', data_status: 'published', is_active: true },
        { id: 12, title: '下書きの求人', data_status: 'draft', is_active: true },
      ],
    })
  })

  it('求人を選ばずに送ると、求人を付けずに送る', async () => {
    renderDialog()
    fireEvent.click(await sendButton())
    await waitFor(() => expect(send).toHaveBeenCalled())
    expect(send.mock.calls[0][0].jobPositionId).toBeUndefined()
  })

  it('公開中の求人だけを選べて、選んだ求人を付けて送る', async () => {
    renderDialog()
    fireEvent.mouseDown(await screen.findByRole('combobox', { name: '添える求人（任意）' }))
    const listbox = await screen.findByRole('listbox')
    expect(within(listbox).queryByText('下書きの求人')).not.toBeInTheDocument()
    fireEvent.click(within(listbox).getByText('Webエンジニア'))

    fireEvent.click(await sendButton())
    await waitFor(() => expect(send).toHaveBeenCalled())
    expect(send.mock.calls[0][0].jobPositionId).toBe(10)
  })

  it('送信に失敗したら、サーバーの文面を出す', async () => {
    send.mockRejectedValue(new Error('選んだ求人は添えられません。自社の公開中の求人を選び直してください'))
    renderDialog()
    fireEvent.click(await sendButton())
    expect(await screen.findByText('選んだ求人は添えられません。自社の公開中の求人を選び直してください')).toBeInTheDocument()
  })

  it('求人を読めなくても、求人なしで送れる', async () => {
    listJobs.mockRejectedValue(new Error('通信に失敗しました'))
    renderDialog()
    expect(await screen.findByText(/求人を読み込めませんでした/)).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: '添える求人（任意）' })).not.toBeInTheDocument()
    fireEvent.click(await sendButton())
    await waitFor(() => expect(send).toHaveBeenCalled())
  })
})
