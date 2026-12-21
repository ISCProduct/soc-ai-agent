/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import CompanyPortalInterviewQuestionsPage from '@/app/company-portal/interview-questions/page'
import { companyInterviewQuestionService } from '@/lib/company/interview-questions'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ company_user_id: 1 }),
    fetchMe: jest.fn().mockResolvedValue({ role: 'owner' }),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/interview-questions', () => ({
  companyInterviewQuestionService: {
    list: jest.fn(),
    create: jest.fn(),
    update: jest.fn(),
    remove: jest.fn(),
  },
}))

const list = companyInterviewQuestionService.list as jest.Mock
const create = companyInterviewQuestionService.create as jest.Mock
const update = companyInterviewQuestionService.update as jest.Mock
const remove = companyInterviewQuestionService.remove as jest.Mock

describe('企業ポータルの面接質問管理', () => {
  beforeEach(() => {
    remove.mockClear()
    list.mockResolvedValue([])
    create.mockResolvedValue(undefined)
    update.mockResolvedValue(undefined)
    remove.mockResolvedValue(undefined)
  })

  it('ownerは面接質問を追加でき、空状態から一覧に反映される', async () => {
    const savedQuestion = {
      id: 8,
      company_id: 2,
      position: '',
      category: '志望動機',
      question_text: '当社を志望した理由を教えてください。',
      priority: 1,
      is_required: true,
    }

    render(<CompanyPortalInterviewQuestionsPage />)
    expect(await screen.findByText('面接質問がまだ登録されていません')).toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: '面接質問を追加' })[0])
    fireEvent.change(screen.getByRole('textbox', { name: /質問カテゴリ/ }), { target: { value: '志望動機' } })
    fireEvent.change(screen.getByRole('textbox', { name: /質問文/ }), {
      target: { value: '当社を志望した理由を教えてください。' },
    })

    list.mockResolvedValue([savedQuestion])
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))
    })

    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      category: '志望動機',
      question_text: '当社を志望した理由を教えてください。',
    }))
    expect(await screen.findByText('当社を志望した理由を教えてください。')).toBeInTheDocument()
  })

  it('memberは質問を閲覧できるが変更操作は表示されない', async () => {
    const { companyAuthService } = jest.requireMock('@/lib/company/auth') as {
      companyAuthService: { fetchMe: jest.Mock }
    }
    companyAuthService.fetchMe.mockResolvedValueOnce({ role: 'member' })
    list.mockResolvedValueOnce([{
      id: 8,
      company_id: 2,
      position: '',
      category: '志望動機',
      question_text: '当社を志望した理由を教えてください。',
      priority: 1,
      is_required: true,
    }])

    render(<CompanyPortalInterviewQuestionsPage />)

    expect(await screen.findByText('当社を志望した理由を教えてください。')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '面接質問を追加' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '編集' })).not.toBeInTheDocument()
  })

  it('キャンセルで閉じる間も質問文を表示し、別の質問を開くと確認文が切り替わる', async () => {
    const question = {
      id: 8, company_id: 2, position: '', category: '技術',
      question_text: 'チームでの開発経験を教えてください。', priority: 1, is_required: true,
    }
    list.mockResolvedValue([question, { ...question, id: 9, question_text: '志望動機を教えてください。' }])
    render(<CompanyPortalInterviewQuestionsPage />)
    fireEvent.click((await screen.findAllByRole('button', { name: '削除' }))[0])
    const dialog = screen.getByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    expect(dialog).toHaveTextContent(`「${question.question_text}」を削除します`)
    expect(remove).not.toHaveBeenCalled()
    await waitFor(() => expect(dialog).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: '削除' })[1])
    const nextDialog = screen.getByRole('dialog')
    expect(nextDialog).toHaveAccessibleDescription(expect.stringContaining('「志望動機を教えてください。」を削除します'))
    await act(async () => {
      fireEvent.click(within(nextDialog).getByRole('button', { name: '削除する' }))
    })
    expect(remove).toHaveBeenCalledTimes(1)
    expect(remove).toHaveBeenCalledWith(9)
    await waitFor(() => expect(nextDialog).not.toBeInTheDocument())
  })

  it('処理中の操作を防ぎ、失敗した質問を同じダイアログから再試行できる', async () => {
    const questionText = 'チームでの開発経験を教えてください。'
    list.mockResolvedValueOnce([{
      id: 8, company_id: 2, position: '', category: '技術',
      question_text: questionText, priority: 1, is_required: true,
    }])
    let rejectDelete!: (error: Error) => void
    remove.mockReturnValueOnce(new Promise<void>((_, reject) => { rejectDelete = reject }))

    render(<CompanyPortalInterviewQuestionsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '削除' }))
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveAccessibleDescription(expect.stringContaining(questionText))
    const confirm = within(dialog).getByRole('button', { name: '削除する' })
    const cancel = within(dialog).getByRole('button', { name: 'キャンセル' })
    fireEvent.click(confirm)
    fireEvent.click(confirm)
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(confirm).toBeDisabled()
    expect(cancel).toBeDisabled()
    expect(remove).toHaveBeenCalledTimes(1)
    expect(remove).toHaveBeenCalledWith(8)

    await act(async () => { rejectDelete(new Error('質問を削除できませんでした')) })
    expect(within(dialog).getByRole('alert')).toHaveTextContent('質問を削除できませんでした')
    expect(confirm).toBeEnabled()

    await act(async () => { fireEvent.click(confirm) })
    expect(remove).toHaveBeenCalledTimes(2)
    expect(dialog).toHaveTextContent(`「${questionText}」を削除します`)
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    expect(screen.queryByText(questionText)).not.toBeInTheDocument()
  })
})
