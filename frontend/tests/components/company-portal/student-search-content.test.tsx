/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StudentSearchContent } from '@/components/company-portal/StudentSearchContent'
import { companyStudentService } from '@/lib/company/students'

const searchParamsStore = { tab: '' as string }

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return {
    useRouter: () => router,
    useSearchParams: () => new URLSearchParams(searchParamsStore.tab ? `tab=${searchParamsStore.tab}` : ''),
  }
})

type MockDialogProps = { studentName: string; onClose: () => void; onSent?: () => void }
// 描画されたダイアログの props（送信完了を後から呼ぶため）
const mockDialogProps: MockDialogProps[] = []

jest.mock('@/components/company-portal/SendScoutDialog', () => ({
  SendScoutDialog: (props: MockDialogProps) => {
    mockDialogProps.push(props)
    return (
      <div role="dialog" aria-label={`${props.studentName}へのスカウト`}>
        <button onClick={props.onClose}>閉じる</button>
      </div>
    )
  },
}))

jest.mock('@/components/company-portal/ScoutHistoryContent', () => ({
  ScoutHistoryContent: () => <div>送信履歴の中身</div>,
}))

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    ensureFreshToken: jest.fn().mockResolvedValue(undefined),
    getAuthHeaders: () => ({}),
  },
}))

jest.mock('@/lib/company/students', () => ({
  companyStudentService: {
    search: jest.fn().mockResolvedValue({ items: [], total: 0 }),
    semanticSearch: jest.fn().mockResolvedValue({ items: [], total: 0 }),
    listTagNames: jest.fn().mockResolvedValue({ items: [] }),
  },
}))

const search = companyStudentService.search as jest.Mock
const semanticSearch = companyStudentService.semanticSearch as jest.Mock

const emptyFilters = {
  industryId: undefined,
  location: undefined,
  skill: undefined,
  tag: undefined,
  limit: 20,
  offset: 0,
}

function studentPage(name: string, total = 1) {
  return { items: [{ user_id: 7, name, tags: [] }], total }
}

describe('StudentSearchContent', () => {
  beforeEach(() => {
    searchParamsStore.tab = ''
    mockDialogProps.length = 0
    search.mockReset()
    search.mockResolvedValue({ items: [], total: 0 })
    semanticSearch.mockReset()
    semanticSearch.mockResolvedValue({ items: [], total: 0 })
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ items: [] }),
    }) as unknown as typeof fetch
  })

  it('学生を探す見出しを出す', async () => {
    render(<StudentSearchContent />)

    expect(await screen.findByRole('heading', { name: '学生を探す' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'ダッシュボードへ' })).not.toBeInTheDocument()
  })

  it('検索の応答が前後しても、最後に出した検索の結果だけを表示する', async () => {
    const resolvers: Array<(v: unknown) => void> = []
    search.mockImplementation(() => new Promise((resolve) => resolvers.push(resolve)))
    const student = (name: string) => ({ items: [{ user_id: name.length, name, tags: [] }], total: 1 })

    const { container } = render(<StudentSearchContent />)
    const form = container.querySelector('form') as HTMLFormElement
    // 初回取得と検索2回を出す（入力欄での Enter はボタンの無効化に関係なく送信される）
    fireEvent.submit(form)
    fireEvent.submit(form)
    expect(resolvers).toHaveLength(3)

    // 最後の検索 → 先の検索 → 初回取得 の順に返る
    await act(async () => resolvers[2](student('最新の学生')))
    await act(async () => resolvers[1](student('古い検索の学生')))
    await act(async () => resolvers[0](student('初回の学生')))

    expect(await screen.findByText('最新の学生')).toBeInTheDocument()
    expect(screen.queryByText('古い検索の学生')).not.toBeInTheDocument()
    expect(screen.queryByText('初回の学生')).not.toBeInTheDocument()
  })

  it('古い検索が後から返っても、最新の検索が終わるまで読み込み中のまま', async () => {
    const resolvers: Array<(v: unknown) => void> = []
    search.mockImplementation(() => new Promise((resolve) => resolvers.push(resolve)))

    const { container } = render(<StudentSearchContent />)
    fireEvent.submit(container.querySelector('form') as HTMLFormElement)
    await act(async () => resolvers[0]({ items: [], total: 0 }))

    expect(screen.getByRole('button', { name: '検索' })).toBeDisabled()
    expect(screen.getByRole('status', { name: '学生一覧を読み込み中' })).toBeInTheDocument()
    await act(async () => resolvers[1]({ items: [], total: 0 }))
    expect(screen.getByRole('button', { name: '検索' })).toBeEnabled()
    expect(screen.queryByRole('status', { name: '学生一覧を読み込み中' })).not.toBeInTheDocument()
    expect(screen.getByText('条件に一致する学生が見つかりませんでした。')).toBeInTheDocument()
  })

  it('条件をクリアすると空の条件で再検索する', async () => {
    render(<StudentSearchContent />)
    const location = await screen.findByLabelText('希望勤務地')
    fireEvent.change(location, { target: { value: '東京' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)

    await screen.findByRole('button', { name: '条件をクリア' })
    fireEvent.click(screen.getByRole('button', { name: '条件をクリア' }))

    await waitFor(() => {
      expect(search).toHaveBeenLastCalledWith(emptyFilters)
    })
    expect(screen.getByLabelText('希望勤務地')).toHaveValue('')
    expect(semanticSearch).not.toHaveBeenCalled()
  })

  it('クリアは意味検索を呼ばない', async () => {
    render(<StudentSearchContent />)
    const query = await screen.findByLabelText('自然文で検索')
    fireEvent.change(query, { target: { value: 'リーダーシップがある学生' } })
    fireEvent.submit(query.closest('form') as HTMLFormElement)

    await waitFor(() => {
      expect(semanticSearch).toHaveBeenCalledTimes(1)
    })

    const callsBeforeClear = search.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: '条件をクリア' }))

    await waitFor(() => {
      expect(search.mock.calls.length).toBe(callsBeforeClear + 1)
    })
    expect(search).toHaveBeenLastCalledWith(emptyFilters)
    expect(semanticSearch).toHaveBeenCalledTimes(1)
    expect(screen.getByLabelText('自然文で検索')).toHaveValue('')
  })

  it('次へは検索した条件で検索する', async () => {
    search.mockResolvedValue(studentPage('東京の学生', 45))
    render(<StudentSearchContent />)
    const location = await screen.findByLabelText('希望勤務地')
    fireEvent.change(location, { target: { value: '東京' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)
    await screen.findByRole('button', { name: '次へ' })

    fireEvent.change(location, { target: { value: '大阪' } })
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))

    await waitFor(() => {
      expect(search).toHaveBeenLastCalledWith({ ...emptyFilters, location: '東京', offset: 20 })
    })
    expect(semanticSearch).not.toHaveBeenCalled()
  })

  it('前へも検索した条件で検索する', async () => {
    search.mockResolvedValue(studentPage('東京の学生', 45))
    render(<StudentSearchContent />)
    const location = await screen.findByLabelText('希望勤務地')
    fireEvent.change(location, { target: { value: '東京' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)
    const next = await screen.findByRole('button', { name: '次へ' })
    fireEvent.click(next)
    await waitFor(() => {
      expect(screen.getByRole('button', { name: '前へ' })).toBeEnabled()
    })

    fireEvent.change(screen.getByLabelText('希望勤務地'), { target: { value: '大阪' } })
    const callsBefore = search.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: '前へ' }))

    await waitFor(() => {
      expect(search.mock.calls.length).toBe(callsBefore + 1)
    })
    expect(search).toHaveBeenLastCalledWith({ ...emptyFilters, location: '東京', offset: 0 })
  })

  it('意味検索の文字を入れても次へは通常検索', async () => {
    search.mockResolvedValue(studentPage('東京の学生', 45))
    render(<StudentSearchContent />)
    const location = await screen.findByLabelText('希望勤務地')
    fireEvent.change(location, { target: { value: '東京' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)
    await screen.findByRole('button', { name: '次へ' })

    fireEvent.change(screen.getByLabelText('自然文で検索'), { target: { value: '未送信の意味検索' } })
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))

    await waitFor(() => {
      expect(search).toHaveBeenLastCalledWith({ ...emptyFilters, location: '東京', offset: 20 })
    })
    expect(semanticSearch).not.toHaveBeenCalled()
  })

  it('検索に失敗しても、ページ送りは表示中の一覧の条件', async () => {
    search
      .mockResolvedValueOnce({ items: [], total: 0 })
      .mockResolvedValueOnce(studentPage('東京の学生', 45))
    render(<StudentSearchContent />)
    const location = await screen.findByLabelText('希望勤務地')
    fireEvent.change(location, { target: { value: '東京' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)
    expect(await screen.findByText('東京の学生')).toBeInTheDocument()

    search.mockRejectedValueOnce(new Error('検索に失敗しました'))
    fireEvent.change(location, { target: { value: '大阪' } })
    fireEvent.submit(location.closest('form') as HTMLFormElement)
    expect(await screen.findByText('検索に失敗しました')).toBeInTheDocument()
    expect(screen.getByText('東京の学生')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('希望勤務地'), { target: { value: '名古屋' } })
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))

    await waitFor(() => {
      expect(search).toHaveBeenLastCalledWith({ ...emptyFilters, location: '東京', offset: 20 })
    })
  })

  it('クリア直後に古い応答が着いても空条件の結果が残る', async () => {
    const resolvers: Array<(value: unknown) => void> = []
    search.mockImplementation(() => new Promise((resolve) => resolvers.push(resolve)))
    const named = (name: string) => ({ items: [{ user_id: 1, name, tags: [] }], total: 1 })

    const { container } = render(<StudentSearchContent />)
    await act(async () => {
      resolvers[0]({ items: [], total: 0 })
    })
    const form = container.querySelector('form') as HTMLFormElement
    fireEvent.change(screen.getByLabelText('希望勤務地'), { target: { value: '東京' } })
    const clearButton = screen.getByRole('button', { name: '条件をクリア' })
    // 再描画前に検索とクリアを連続で出す（検索中はクリアが disabled になるため）
    await act(async () => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
      clearButton.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    })
    expect(resolvers).toHaveLength(3)

    await act(async () => {
      resolvers[2](named('クリアの学生'))
    })
    await act(async () => {
      resolvers[1](named('検索の学生'))
    })

    expect(await screen.findByText('クリアの学生')).toBeInTheDocument()
    expect(screen.queryByText('検索の学生')).not.toBeInTheDocument()
    expect(screen.queryByText('初回の学生')).not.toBeInTheDocument()
  })

  it('カードはリンクで、詳細ページを指す', async () => {
    search.mockResolvedValue(studentPage('山田太郎', 1))
    render(<StudentSearchContent />)

    const link = await screen.findByRole('link', { name: /山田/ })
    expect(link).toHaveAttribute('href', '/company-portal/students/7')
    expect(link.tabIndex).toBeGreaterThanOrEqual(0)
  })

  it('検索中はクリアも無効', async () => {
    search.mockResolvedValueOnce({ items: [], total: 0 })
    render(<StudentSearchContent />)
    await waitFor(() => {
      expect(screen.getByRole('button', { name: '条件をクリア' })).toBeEnabled()
    })

    search.mockImplementation(() => new Promise(() => {}))
    fireEvent.submit(screen.getByLabelText('希望勤務地').closest('form') as HTMLFormElement)
    expect(screen.getByRole('button', { name: '条件をクリア' })).toBeDisabled()
  })

  it('一覧の取得に失敗したらサーバーの理由を出し、「条件に一致する学生がいない」は出さない', async () => {
    search.mockRejectedValue(new Error('企業の審査が完了するまで学生情報の閲覧とスカウト送信はできません'))

    render(<StudentSearchContent />)

    expect(await screen.findByText('企業の審査が完了するまで学生情報の閲覧とスカウト送信はできません')).toBeInTheDocument()
    expect(screen.queryByText('学生一覧の取得に失敗しました')).not.toBeInTheDocument()
    expect(screen.queryByText('条件に一致する学生が見つかりませんでした。')).not.toBeInTheDocument()
  })

  it('審査前の企業には仮名で一覧を出し、案内を表示して詳細へは進まない（SOCAIAGENT-907）', async () => {
    const { useRouter } = jest.requireMock('next/navigation') as { useRouter: () => { push: jest.Mock } }
    const router = useRouter()
    router.push.mockClear()
    search.mockResolvedValue({
      restricted: true,
      total: 1,
      items: [{ user_id: 0, name: '', school_name: '', target_level: 'IT', pseudonym: '学生 K7Q2M', tags: [] }],
    })

    render(<StudentSearchContent />)

    const card = await screen.findByText('学生 K7Q2M')
    expect(screen.getByText(/企業の審査が完了するまでは、学生を仮名で表示し/)).toBeInTheDocument()
    expect(screen.getByLabelText('自然文で検索')).toBeDisabled()
    fireEvent.click(card)
    expect(router.push).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'スカウトを送る' })).not.toBeInTheDocument()
  })

  it('スカウト送信済みの学生はカードに送信済み状態を文字で表示する（SOCAIAGENT-918）', async () => {
    search.mockResolvedValue({
      items: [{ user_id: 7, name: '山田太郎', tags: [], scout_status: 'sent' }],
      total: 1,
    })
    render(<StudentSearchContent />)

    expect(await screen.findByText('山田太郎')).toBeInTheDocument()
    expect(screen.getByText('未読')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'スカウトを送る' })).toBeInTheDocument()
  })

  it('未送信の学生は未送信と表示する', async () => {
    search.mockResolvedValue(studentPage('佐藤花子', 1))
    render(<StudentSearchContent />)

    expect(await screen.findByText('佐藤花子')).toBeInTheDocument()
    expect(screen.getByText('未送信')).toBeInTheDocument()
  })

  it('送信履歴タブを開くと履歴コンテンツを出す', async () => {
    searchParamsStore.tab = 'history'
    render(<StudentSearchContent />)

    expect(await screen.findByText('送信履歴の中身')).toBeInTheDocument()
    expect(screen.queryByLabelText('希望勤務地')).not.toBeInTheDocument()
  })

  it('送信履歴タブをクリックすると URL を置き換える', async () => {
    const { useRouter } = jest.requireMock('next/navigation') as {
      useRouter: () => { replace: jest.Mock }
    }
    const router = useRouter()
    router.replace.mockClear()
    render(<StudentSearchContent />)

    fireEvent.click(await screen.findByRole('tab', { name: '送信履歴' }))
    expect(router.replace).toHaveBeenCalledWith('/company-portal/students?tab=history')
  })

  it('審査前（restricted）の一覧ではスカウト状態の表示を出さない', async () => {
    search.mockResolvedValue({ items: [{ user_id: 0, pseudonym: '学生 ABCDE', tags: [] }], total: 1, restricted: true })
    render(<StudentSearchContent />)

    expect(await screen.findByText('学生 ABCDE')).toBeInTheDocument()
    expect(screen.queryByText('未送信')).not.toBeInTheDocument()
  })

  it('タブと表示中の内容を ARIA で関連付ける', async () => {
    render(<StudentSearchContent />)

    const tab = await screen.findByRole('tab', { name: '学生を探す' })
    const panel = screen.getByRole('tabpanel')
    expect(tab).toHaveAttribute('aria-controls', panel.id)
    expect(panel).toHaveAttribute('aria-labelledby', tab.id)
  })

  it('前の学生への送信が後から終わっても、開き直した別の学生のダイアログは閉じない', async () => {
    search.mockResolvedValue({
      items: [
        { user_id: 7, name: '山田太郎', tags: [] },
        { user_id: 8, name: '佐藤花子', tags: [] },
      ],
      total: 2,
    })
    render(<StudentSearchContent />)
    await screen.findByText('山田太郎')
    const [scoutA, scoutB] = screen.getAllByRole('button', { name: 'スカウトを送る' })

    fireEvent.click(scoutA)
    const sentA = mockDialogProps[mockDialogProps.length - 1].onSent
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    fireEvent.click(scoutB)
    expect(screen.getByRole('dialog', { name: '佐藤花子へのスカウト' })).toBeInTheDocument()

    // 山田さんへの送信がいま終わった
    await act(async () => sentA?.())

    expect(screen.getByRole('dialog', { name: '佐藤花子へのスカウト' })).toBeInTheDocument()
  })

  it('送信前に出した検索の応答が送信完了の後に着いても、送った学生を未送信に戻さない', async () => {
    search.mockResolvedValue(studentPage('山田太郎', 1))
    const { container } = render(<StudentSearchContent />)
    await screen.findByText('山田太郎')

    fireEvent.click(screen.getByRole('button', { name: 'スカウトを送る' }))
    const sent = mockDialogProps[mockDialogProps.length - 1].onSent
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))

    // 送信中に検索を出す（応答は送信前の状態 = 未送信）
    let resolveSearch: (v: unknown) => void = () => {}
    search.mockImplementation(() => new Promise((resolve) => (resolveSearch = resolve)))
    fireEvent.submit(container.querySelector('form') as HTMLFormElement)

    await act(async () => sent?.())
    await act(async () => resolveSearch(studentPage('山田太郎', 1)))

    expect(await screen.findByText('山田太郎')).toBeInTheDocument()
    expect(screen.getByText('未読')).toBeInTheDocument()
    expect(screen.queryByText('未送信')).not.toBeInTheDocument()
  })
})
