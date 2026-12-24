/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import CompanyPortalJobsPage from '@/app/company-portal/jobs/page'
import { companyJobService } from '@/lib/company/jobs'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    fetchMe: jest.fn().mockResolvedValue({ role: 'owner', name: '担当' }),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/jobs', () => ({
  isPublished: (job: { data_status: string; is_active: boolean }) =>
    job.data_status === 'published' && job.is_active,
  companyJobService: {
    list: jest.fn(),
    create: jest.fn(),
    update: jest.fn(),
    setPublished: jest.fn(),
    remove: jest.fn(),
  },
}))

const list = companyJobService.list as jest.Mock
const remove = companyJobService.remove as jest.Mock
const create = companyJobService.create as jest.Mock
const setPublished = companyJobService.setPublished as jest.Mock

const JOB = {
  id: 7,
  title: 'バックエンド',
  description: '',
  job_url: '',
  job_category_id: 0,
  min_salary: 0,
  max_salary: 0,
  employment_type: '',
  work_location: '東京',
  remote_option: false,
  required_skills: '',
  preferred_skills: '',
  data_status: 'draft',
  is_active: true,
  created_at: '',
  updated_at: '',
}

async function openNewJob(title: string) {
  fireEvent.click(await screen.findByRole('button', { name: '求人を作る' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.change(within(dialog).getByLabelText(/職種名/), { target: { value: title } })
  return dialog
}

describe('求人管理', () => {
  beforeEach(() => {
    remove.mockReset()
    list.mockResolvedValue({
      jobs: [
        {
          id: 7,
          title: 'バックエンド',
          description: '',
          job_url: '',
          job_category_id: 0,
          min_salary: 0,
          max_salary: 0,
          employment_type: '',
          work_location: '東京',
          remote_option: false,
          required_skills: '',
          preferred_skills: '',
          data_status: 'draft',
          is_active: true,
          created_at: '',
          updated_at: '',
        },
      ],
      companyPublished: true,
    })
    remove.mockResolvedValue(undefined)
  })

  it('編集から確認したあと求人を削除する', async () => {
    render(<CompanyPortalJobsPage />)

    expect(await screen.findByText('バックエンド')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '編集' }))
    fireEvent.click(screen.getByRole('button', { name: 'この求人を削除' }))
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: '削除する' }))
    })

    expect(remove).toHaveBeenCalledWith(7)
  })

  it('削除失敗の理由を確認ダイアログ内に表示し、戻って開き直すと消える', async () => {
    remove.mockRejectedValueOnce(new Error('この求人は現在削除できません'))
    render(<CompanyPortalJobsPage />)
    await screen.findByText(JOB.title)
    fireEvent.click(screen.getByRole('button', { name: '編集' }))
    const openDelete = () => fireEvent.click(screen.getByRole('button', { name: 'この求人を削除' }))

    openDelete()
    const dialog = screen.getByRole('dialog', { name: '求人を削除' })
    const confirm = within(dialog).getByRole('button', { name: '削除する' })
    const cancel = within(dialog).getByRole('button', { name: 'キャンセル' })
    expect(cancel).toHaveFocus()
    await act(async () => { fireEvent.click(confirm) })
    expect(within(dialog).getByRole('alert')).toHaveTextContent('この求人は現在削除できません')
    expect(remove).toHaveBeenCalledTimes(1)

    fireEvent.click(cancel)
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    openDelete()
    expect(within(screen.getByRole('dialog', { name: '求人を削除' })).queryByRole('alert')).not.toBeInTheDocument()
  })

  it('削除後の一覧再取得に失敗してもエラーを残し、消した求人は一覧から外す', async () => {
    list.mockResolvedValueOnce({
      jobs: [
        {
          id: 7,
          title: 'バックエンド',
          description: '',
          job_url: '',
          job_category_id: 0,
          min_salary: 0,
          max_salary: 0,
          employment_type: '',
          work_location: '東京',
          remote_option: false,
          required_skills: '',
          preferred_skills: '',
          data_status: 'draft',
          is_active: true,
          created_at: '',
          updated_at: '',
        },
      ],
      companyPublished: true,
    })
    list.mockRejectedValueOnce(new Error('通信エラー'))

    render(<CompanyPortalJobsPage />)

    expect(await screen.findByText('バックエンド')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '編集' }))
    fireEvent.click(screen.getByRole('button', { name: 'この求人を削除' }))
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: '削除する' }))
    })

    expect(await screen.findByText(/削除は完了しています/)).toBeInTheDocument()
    expect(screen.queryByText('バックエンド')).not.toBeInTheDocument()
  })

  it('求人が0件のとき理由と次の操作を表示する（SOCAIAGENT-401）', async () => {
    list.mockResolvedValueOnce({ jobs: [], companyPublished: true })

    render(<CompanyPortalJobsPage />)

    expect(await screen.findByText('求人がまだありません')).toBeInTheDocument()
    expect(
      screen.getByText('求人がないと学生からの応募は発生しません。職種名だけで作成できます。'),
    ).toBeInTheDocument()
    // ヘッダーとEmpty state双方に「求人を作る」ボタンがある
    expect(screen.getAllByRole('button', { name: '求人を作る' })).toHaveLength(2)
  })

  it('非ownerが求人0件を見たとき、作成ボタンの代わりに案内文を出す（SOCAIAGENT-401）', async () => {
    const { companyAuthService } = jest.requireMock('@/lib/company/auth') as {
      companyAuthService: { fetchMe: jest.Mock }
    }
    companyAuthService.fetchMe.mockResolvedValueOnce({ role: 'member', name: '担当' })
    list.mockResolvedValueOnce({ jobs: [], companyPublished: true })

    render(<CompanyPortalJobsPage />)

    expect(await screen.findByText('求人がまだありません')).toBeInTheDocument()
    expect(screen.getByText('求人の作成は管理者のみ行えます。')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '求人を作る' })).not.toBeInTheDocument()
  })
})

describe('求人の保存失敗と再取得（SOCAIAGENT-785）', () => {
  const SAVE_ERROR = '保存失敗（テスト）'
  const LOAD_ERROR = '取得失敗（テスト）'

  beforeEach(() => {
    list.mockResolvedValue({ jobs: [JOB], companyPublished: true })
    create.mockReset()
    setPublished.mockReset()
  })

  it('保存に失敗するとダイアログの中にエラーを出す', async () => {
    create.mockRejectedValue(new Error(SAVE_ERROR))
    render(<CompanyPortalJobsPage />)
    const dialog = await openNewJob('新しい職種')
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))

    expect(await within(dialog).findByText(SAVE_ERROR)).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/職種名/)).toHaveValue('新しい職種')
    expect(screen.getAllByText(SAVE_ERROR)).toHaveLength(1)
    expect(dialog.contains(screen.getByText(SAVE_ERROR))).toBe(true)
  })

  it('保存中はダイアログを閉じられない', async () => {
    let release: () => void = () => {}
    create.mockImplementation(() => new Promise<void>((resolve) => { release = resolve }))
    render(<CompanyPortalJobsPage />)
    const dialog = await openNewJob('新しい職種')
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))

    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'キャンセル' })).toBeDisabled())
    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await act(async () => { release() })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('開き直すと前回の保存エラーが消える', async () => {
    create.mockRejectedValue(new Error(SAVE_ERROR))
    render(<CompanyPortalJobsPage />)
    const dialog = await openNewJob('新しい職種')
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))
    expect(await within(dialog).findByText(SAVE_ERROR)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const reopened = await openNewJob('別の職種')
    expect(within(reopened).queryByText(SAVE_ERROR)).not.toBeInTheDocument()
  })

  it('保存を押すと前回のエラーが消える', async () => {
    let resolveSecond: () => void = () => {}
    create.mockRejectedValueOnce(new Error(SAVE_ERROR))
    create.mockImplementationOnce(() => new Promise<void>((resolve) => { resolveSecond = resolve }))
    render(<CompanyPortalJobsPage />)
    const dialog = await openNewJob('新しい職種')
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))
    expect(await within(dialog).findByText(SAVE_ERROR)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))
    await waitFor(() => expect(within(dialog).queryByText(SAVE_ERROR)).not.toBeInTheDocument())
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await act(async () => { resolveSecond() })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.queryByText(SAVE_ERROR)).not.toBeInTheDocument()
  })

  it('保存は成功し再取得だけ失敗するとエラーが残る', async () => {
    list.mockResolvedValueOnce({ jobs: [JOB], companyPublished: true })
    list.mockRejectedValueOnce(new Error(LOAD_ERROR))
    create.mockResolvedValue(undefined)
    render(<CompanyPortalJobsPage />)
    const dialog = await openNewJob('新しい職種')
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(await screen.findByText(LOAD_ERROR)).toBeInTheDocument()
  })

  it('公開切り替え後の再取得失敗でエラーが残る', async () => {
    list.mockResolvedValueOnce({ jobs: [JOB], companyPublished: true })
    list.mockRejectedValueOnce(new Error(LOAD_ERROR))
    setPublished.mockResolvedValue({ companyPublished: true })
    render(<CompanyPortalJobsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '公開する' }))
    expect(await screen.findByText(LOAD_ERROR)).toBeInTheDocument()
  })

  it('再取得が成功するとエラーが消える', async () => {
    setPublished
      .mockRejectedValueOnce(new Error('公開失敗（テスト）'))
      .mockResolvedValueOnce({ companyPublished: true })
    render(<CompanyPortalJobsPage />)
    const publish = await screen.findByRole('button', { name: '公開する' })
    fireEvent.click(publish)
    expect(await screen.findByText('公開失敗（テスト）')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '公開する' }))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })
})

// SOCAIAGENT-1015: 一覧の取得の失敗を「求人が 0 件」と誤解させない。操作の失敗では一覧を消さない
describe('求人一覧の取得失敗', () => {
  beforeEach(() => {
    list.mockReset()
    setPublished.mockReset()
  })

  it('一覧の取得に失敗したら、エラーと再読み込みだけを出し「求人がまだありません」は出さない', async () => {
    list.mockRejectedValueOnce(new Error('リクエストに失敗しました'))
    render(<CompanyPortalJobsPage />)

    expect(await screen.findByText('求人を取得できませんでした')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
    expect(screen.queryByText('求人がまだありません')).not.toBeInTheDocument()
  })

  it('再読み込みで取得できたら、エラーを消して一覧を出す', async () => {
    list
      .mockRejectedValueOnce(new Error('リクエストに失敗しました'))
      .mockResolvedValueOnce({ jobs: [JOB], companyPublished: true })
    render(<CompanyPortalJobsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('バックエンド')).toBeInTheDocument()
    expect(screen.queryByText('求人を取得できませんでした')).not.toBeInTheDocument()
  })

  it('公開の切り替え（操作）が失敗しても、一覧は消さず再読み込みも出さない', async () => {
    list.mockResolvedValue({ jobs: [JOB], companyPublished: true })
    setPublished.mockRejectedValueOnce(new Error('公開失敗（テスト）'))
    render(<CompanyPortalJobsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '公開する' }))

    expect(await screen.findByText('公開失敗（テスト）')).toBeInTheDocument()
    expect(screen.getByText('バックエンド')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '再読み込み' })).not.toBeInTheDocument()
  })
})
