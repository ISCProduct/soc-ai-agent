/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import CompanyPortalSettingsPage from '@/app/company-portal/settings/page'
import { companyProfileService } from '@/lib/company/profile'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    fetchMe: jest.fn().mockResolvedValue({ role: 'owner', company_user_id: 1 }),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/profile', () => ({
  companyNameChangeNotice: () => null,
  notifyCompanyNameChanged: jest.fn(),
  companyProfileService: {
    get: jest.fn(),
    listMembers: jest.fn(),
    update: jest.fn(),
    invite: jest.fn(),
    setDisabled: jest.fn(),
  },
}))

const service = companyProfileService as jest.Mocked<typeof companyProfileService>

// SOCAIAGENT-743: 招待の失敗は招待ダイアログの中に出す。処理中は閉じない（閉じると失敗が見えない）
describe('企業ポータル設定: 担当者の招待', () => {
  beforeEach(() => {
    service.get.mockResolvedValue({
      id: 1, name: 'サンプル株式会社', description: '', industry: '', location: '', website_url: '', logo_url: '',
      founded_year: 0, employee_count: 0, culture: '', work_style: '', welfare_details: '', main_business: '',
      data_status: 'published', is_active: true, corporate_number: '',
    })
    service.listMembers.mockResolvedValue([])
  })

  it('処理中は Esc・キャンセルで閉じず、失敗をダイアログの中に出す', async () => {
    let rejectInvite: (e: Error) => void = () => {}
    service.invite.mockReturnValue(new Promise((_, reject) => { rejectInvite = reject }))
    render(<CompanyPortalSettingsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '担当者を招待' }))
    const dialog = screen.getByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText(/メールアドレス/), { target: { value: 'user@example.com' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '招待する' }))

    expect(within(dialog).getByRole('button', { name: 'キャンセル' })).toBeDisabled()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await act(async () => rejectInvite(new Error('招待できませんでした')))
    expect(within(screen.getByRole('dialog')).getByText('招待できませんでした')).toBeInTheDocument()
  })
})
