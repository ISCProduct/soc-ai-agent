/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import CompanyPortalSettingsPage from '@/app/company-portal/settings/page'
import { companyAuthService } from '@/lib/company/auth'
import { companyProfileService } from '@/lib/company/profile'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    fetchMe: jest.fn(),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/profile', () => ({
  companyNameChangeNotice: () => null,
  notifyCompanyNameChanged: jest.fn(),
  companyProfileService: {
    get: jest.fn(),
    listMembers: jest.fn().mockResolvedValue([]),
    update: jest.fn(),
    invite: jest.fn(),
    setDisabled: jest.fn(),
  },
}))

const auth = companyAuthService as jest.Mocked<typeof companyAuthService>
const service = companyProfileService as jest.Mocked<typeof companyProfileService>

const profile = (founded: number, employees: number) => ({
  id: 1,
  name: 'サンプル株式会社',
  description: '',
  industry: '',
  location: '',
  website_url: '',
  logo_url: '',
  founded_year: founded,
  employee_count: employees,
  culture: '',
  work_style: '',
  welfare_details: '',
  main_business: '',
  data_status: 'published' as const,
  is_active: true,
  corporate_number: '',
})

describe('企業ポータル設定: 設立年と従業員数', () => {
  beforeEach(() => {
    auth.fetchMe.mockResolvedValue({ role: 'owner', company_user_id: 1, company_id: 1, email: 'a@example.com', name: '担当' })
    service.listMembers.mockResolvedValue([])
    service.get.mockResolvedValue(profile(0, 0))
    service.update.mockImplementation(async (form) => profile(form.founded_year ?? 0, form.employee_count ?? 0))
  })

  it('未設定の 0 は空欄で、数値が入っていればその値を出す', async () => {
    const { unmount } = render(<CompanyPortalSettingsPage />)
    expect(await screen.findByLabelText('設立年')).toHaveValue(null)
    expect(screen.getByLabelText('従業員数')).toHaveValue(null)
    unmount()

    service.get.mockResolvedValue(profile(2015, 120))
    render(<CompanyPortalSettingsPage />)
    expect(await screen.findByLabelText('設立年')).toHaveValue(2015)
    expect(screen.getByLabelText('従業員数')).toHaveValue(120)
  })

  it('欄を空にして保存すると 0 を送り、空のまま残す', async () => {
    service.get.mockResolvedValue(profile(2015, 120))
    render(<CompanyPortalSettingsPage />)
    const year = await screen.findByLabelText('設立年')
    fireEvent.change(year, { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: '保存' }))
    await screen.findByText('企業情報を保存しました')
    expect(service.update).toHaveBeenCalledWith(expect.objectContaining({ founded_year: 0 }))
    expect(service.update.mock.calls[0][0].founded_year).not.toBeNull()
    expect(screen.getByLabelText('設立年')).toHaveValue(null)
  })

  it('空欄に年を入れて保存すると、その年を送る', async () => {
    render(<CompanyPortalSettingsPage />)
    fireEvent.change(await screen.findByLabelText('設立年'), { target: { value: '2015' } })
    fireEvent.click(screen.getByRole('button', { name: '保存' }))
    await screen.findByText('企業情報を保存しました')
    expect(service.update).toHaveBeenCalledWith(expect.objectContaining({ founded_year: 2015 }))
  })

  it('オーナーでない担当者は欄が無効で、未設定なら空', async () => {
    auth.fetchMe.mockResolvedValue({ role: 'member', company_user_id: 2, company_id: 1, email: 'b@example.com', name: 'メンバー' })
    render(<CompanyPortalSettingsPage />)
    expect(await screen.findByLabelText('設立年')).toBeDisabled()
    expect(screen.getByLabelText('従業員数')).toBeDisabled()
    expect(screen.getByLabelText('設立年')).toHaveValue(null)
  })

  it('設立年が不正なら、その文言を出す', async () => {
    service.update.mockRejectedValue(new Error('設立年が不正です'))
    render(<CompanyPortalSettingsPage />)
    fireEvent.change(await screen.findByLabelText('設立年'), { target: { value: '1799' } })
    fireEvent.click(screen.getByRole('button', { name: '保存' }))
    expect(await screen.findByText('設立年が不正です')).toBeInTheDocument()
  })
})

const member = (over: Record<string, unknown> = {}) => ({
  id: 2, name: '山田', email: 'yamada@example.com', role: 'member' as const, disabled: false, ...over,
})

describe('企業ポータル設定: 担当者の無効化 (SOCAIAGENT-1010)', () => {
  beforeEach(() => {
    auth.fetchMe.mockResolvedValue({ role: 'owner', company_user_id: 1, company_id: 1, email: 'a@example.com', name: '担当' })
    service.get.mockResolvedValue(profile(0, 0))
    service.setDisabled.mockReset().mockResolvedValue(undefined as never)
  })

  it('無効にするは確認ダイアログで確定するまで実行せず、確定後に完了を通知する', async () => {
    service.listMembers.mockResolvedValue([member()] as never)
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('山田さんを無効にしますか？')
    expect(service.setDisabled).not.toHaveBeenCalled()

    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '無効にする' }))

    await waitFor(() => expect(service.setDisabled).toHaveBeenCalledWith(2, true))
    expect(await screen.findByText('山田さんを無効にしました')).toBeInTheDocument()
  })

  it('キャンセルすると実行しない', async () => {
    service.listMembers.mockResolvedValue([member()] as never)
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(service.setDisabled).not.toHaveBeenCalled()
  })

  it('有効にするは元に戻す操作なので確認なしで実行し、完了を通知する', async () => {
    service.listMembers.mockResolvedValue([member({ disabled: true })] as never)
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '有効にする' }))

    await waitFor(() => expect(service.setDisabled).toHaveBeenCalledWith(2, false))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(await screen.findByText('山田さんを有効にしました')).toBeInTheDocument()
  })

  it('失敗したときは完了通知を出さずエラーを出す', async () => {
    service.listMembers.mockResolvedValue([member()] as never)
    service.setDisabled.mockRejectedValue(new Error('変更できませんでした'))
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    fireEvent.click(await within(await screen.findByRole('dialog')).findByRole('button', { name: '無効にする' }))

    expect(await screen.findByText('変更できませんでした')).toBeInTheDocument()
    expect(screen.queryByText(/無効にしました/)).not.toBeInTheDocument()
  })

  it('失敗のあとに再試行して成功したら、古いエラーを消して完了だけを出す', async () => {
    service.listMembers.mockResolvedValue([member()] as never)
    service.setDisabled.mockRejectedValueOnce(new Error('変更できませんでした')).mockResolvedValue(undefined as never)
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    fireEvent.click(await within(await screen.findByRole('dialog')).findByRole('button', { name: '無効にする' }))
    expect(await screen.findByText('変更できませんでした')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    fireEvent.click(await within(await screen.findByRole('dialog')).findByRole('button', { name: '無効にする' }))

    expect(await screen.findByText('山田さんを無効にしました')).toBeInTheDocument()
    expect(screen.queryByText('変更できませんでした')).not.toBeInTheDocument()
  })

  it('確認ダイアログは氏名と影響を示し、確定ボタンは「無効にする」', async () => {
    service.listMembers.mockResolvedValue([member()] as never)
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('山田さんを無効にしますか？')
    expect(dialog).toHaveTextContent('この担当者は企業ポータルにログインできなくなります')
    expect(dialog).not.toHaveTextContent('yamada@example.com')
  })

  it('失敗したとき、前に出ていた完了通知は消える', async () => {
    service.listMembers.mockResolvedValue([member({ disabled: true }), member({ id: 3, name: '佐藤', email: 's@example.com' })] as never)
    service.setDisabled.mockResolvedValueOnce(undefined as never).mockRejectedValueOnce(new Error('変更できませんでした'))
    render(<CompanyPortalSettingsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '有効にする' }))
    expect(await screen.findByText('山田さんを有効にしました')).toBeInTheDocument()

    fireEvent.click(await screen.findByRole('button', { name: '無効にする' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '無効にする' }))

    expect(await screen.findByText('変更できませんでした')).toBeInTheDocument()
    expect(screen.queryByText('山田さんを有効にしました')).not.toBeInTheDocument()
  })
})
