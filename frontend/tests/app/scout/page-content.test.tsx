/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/scout/page-content'
import { studentScoutService, type StudentScoutList } from '@/lib/scout/api'
import { UserFacingApiError } from '@/lib/user-facing-error'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn(), back: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ id: 1, is_guest: false }),
  },
}))

jest.mock('@/lib/scout/api', () => ({
  SCOUT_STATUS_LABEL: { sent: '未読', viewed: '既読', accepted: '承諾', declined: '辞退' },
  studentScoutService: {
    list: jest.fn(),
    view: jest.fn(),
    accept: jest.fn(),
    decline: jest.fn(),
    blockCompany: jest.fn(),
  },
}))

jest.mock('@/lib/resume-sharing', () => ({
  resumeSharing: { documents: jest.fn().mockResolvedValue([]), create: jest.fn() },
}))

const list = studentScoutService.list as jest.Mock
const view = studentScoutService.view as jest.Mock
const accept = studentScoutService.accept as jest.Mock
const decline = studentScoutService.decline as jest.Mock
const blockCompany = studentScoutService.blockCompany as jest.Mock

function scout(id: number, companyName: string) {
  return {
    id,
    company_id: 8,
    company_name: companyName,
    message: `${companyName}からの本文`,
    status: 'sent' as const,
    created_at: '2026-10-02T00:00:00Z',
  }
}

describe('学生のスカウト受信箱', () => {
  beforeEach(() => {
    list.mockReset()
    view.mockReset()
    accept.mockReset()
    decline.mockReset()
    blockCompany.mockReset()
    list.mockImplementation(async (params?: { offset?: number }) => ({
      items: [scout((params?.offset ?? 0) + 1, params?.offset ? '次の企業' : 'デモ株式会社')],
      total: 31,
      blocked_company_ids: [],
    }))
    view.mockResolvedValue({ id: 1, company_id: 8, status: 'viewed', message: '本文' })
    accept.mockResolvedValue({ id: 1, status: 'accepted' })
    decline.mockResolvedValue({ id: 1, status: 'declined' })
    blockCompany.mockResolvedValue(undefined)
  })

  it('企業が添えた公開中の求人の名前を出す（SOCAIAGENT-1045）', async () => {
    list.mockReset()
    list.mockResolvedValue({
      items: [{ ...scout(1, 'デモ株式会社'), job_title: 'Webエンジニア' }, scout(2, '別の企業')],
      total: 2,
      blocked_company_ids: [],
    })
    render(<PageContent />)

    expect(await screen.findByText('求人: Webエンジニア')).toBeInTheDocument()
    expect(screen.getAllByText(/^求人:/)).toHaveLength(1)
  })

  it('31件目以降は offset を付けて次ページを読む', async () => {
    let resolveNext!: (value: StudentScoutList) => void
    render(<PageContent />)

    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()
    expect(list).toHaveBeenCalledWith({ limit: 30, offset: 0 })

    list.mockImplementationOnce(() => new Promise<StudentScoutList>((resolve) => { resolveNext = resolve }))
    const nextButton = screen.getByRole('button', { name: '次へ' })
    nextButton.focus()
    fireEvent.click(nextButton)

    expect(screen.getByRole('heading', { name: '受け取ったスカウト' })).toBeInTheDocument()
    expect(screen.getByText('デモ株式会社')).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: 'スカウトを読み込み中...' })).not.toBeInTheDocument()
    expect(nextButton).toHaveFocus()

    resolveNext({ items: [scout(31, '次の企業')], total: 31, blocked_company_ids: [] })

    expect(await screen.findByText('次の企業')).toBeInTheDocument()
    expect(list).toHaveBeenLastCalledWith({ limit: 30, offset: 30 })
    expect(screen.getByText('31–31 / 31件')).toBeInTheDocument()
    expect(nextButton).toHaveFocus()
    expect(nextButton).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(nextButton)
    expect(list).toHaveBeenCalledTimes(2)

    const previousButton = screen.getByRole('button', { name: '前へ' })
    previousButton.focus()
    fireEvent.click(previousButton)
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()
    expect(previousButton).toHaveFocus()
    expect(previousButton).toHaveAttribute('aria-disabled', 'true')
  })

  it('初回の取得に失敗しても、届いていないとは言わない', async () => {
    list.mockRejectedValueOnce(new Error('取得できませんでした'))
    render(<PageContent />)
    expect(await screen.findByRole('alert')).toHaveTextContent('スカウトを取得できませんでした')
    expect(screen.queryByText('届いているスカウトはまだありません')).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: '公開設定を確認' })).not.toBeInTheDocument()
  })

  it('次への取得に失敗しても、表示範囲は進まない', async () => {
    render(<PageContent />)
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()
    expect(screen.getByText('1–30 / 31件')).toBeInTheDocument()
    list.mockRejectedValueOnce(new Error('次のページを取得できませんでした'))
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))
    const failed = await screen.findByRole('alert')
    expect(failed).toHaveTextContent('スカウトを取得できませんでした')
    expect(screen.getByText('1–30 / 31件')).toBeInTheDocument()
    expect(screen.getByText('デモ株式会社')).toBeInTheDocument()
    fireEvent.click(within(failed).getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText('次の企業')).toBeInTheDocument()
    expect(list).toHaveBeenLastCalledWith({ limit: 30, offset: 30 })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('ブロックに失敗したらダイアログ内にエラーを出し、エラーだけ閉じられる', async () => {
    blockCompany.mockRejectedValueOnce(new Error('internal failure'))
    render(<PageContent />)
    await screen.findByText('デモ株式会社')
    fireEvent.click(screen.getByRole('button', { name: 'この企業をブロック' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'ブロックする' }))
    const failed = await within(dialog).findByRole('alert')
    expect(failed).toHaveTextContent('ブロックに失敗しました')
    fireEvent.click(within(failed).getByRole('button', { name: '閉じる' }))
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument()
    expect(dialog).toBeInTheDocument()
  })

  it.each([
    ['このスカウトを承諾', accept, 422, '辞退したスカウトは承諾できません'],
    ['このスカウトを辞退', decline, 404, 'スカウトが見つかりません'],
    ['この企業をブロック', blockCompany, 422, '企業が指定されていません'],
  ] as const)('%sに失敗したら利用者向けの理由を表示する', async (button, action, status, message) => {
    action.mockRejectedValueOnce(new UserFacingApiError(message, status))
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: button }))

    if (action === accept || action === blockCompany) {
      const dialog = await screen.findByRole('dialog')
      fireEvent.click(within(dialog).getByRole('button', { name: action === accept ? '承諾する' : 'ブロックする' }))
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(message)
    } else {
      fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '辞退する' }))
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    }
  })

  it('内容確認・辞退・ブロックは studentScoutService を通す', async () => {
    render(<PageContent />)
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '内容を確認' }))
    expect(view).toHaveBeenCalledWith(1)
    fireEvent.click(await screen.findByRole('button', { name: '閉じる' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'このスカウトを承諾' }))
    fireEvent.click(await screen.findByRole('button', { name: '承諾する' }))
    await waitFor(() => expect(accept).toHaveBeenCalledWith(1))
    await waitFor(() => expect(screen.getByRole('button', { name: 'このスカウトを辞退' })).toBeEnabled())

    fireEvent.click(screen.getByRole('button', { name: 'このスカウトを辞退' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '辞退する' }))
    await waitFor(() => expect(decline).toHaveBeenCalledWith(1))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'この企業をブロック' }))
    fireEvent.click(await screen.findByRole('button', { name: 'ブロックする' }))
    await waitFor(() => expect(blockCompany).toHaveBeenCalledWith(8))
  })

  it('辞退は確認ダイアログを出し、キャンセルでは API を呼ばない（SOCAIAGENT-1008）', async () => {
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを辞退' }))
    expect(decline).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('dialog', { name: 'このスカウトを辞退しますか？' })
    expect(dialog).toHaveTextContent('デモ株式会社')
    expect(dialog).toHaveTextContent('辞退すると元に戻せません。')
    expect(within(dialog).getByRole('button', { name: 'キャンセル' })).toHaveFocus()
    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(decline).not.toHaveBeenCalled()
  })

  it('承諾済みでキャンセルしても表示は承諾済みのまま（SOCAIAGENT-1008）', async () => {
    list.mockResolvedValue({ items: [{ ...scout(1, 'デモ株式会社'), status: 'accepted' }], total: 1, blocked_company_ids: [] })
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを辞退' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(decline).not.toHaveBeenCalled()
    expect(screen.getByText('承諾')).toBeInTheDocument()
  })

  it('辞退の送信中はダイアログを閉じず、確定を連打しても1回しか呼ばない（SOCAIAGENT-1008）', async () => {
    let resolveDecline: (v: { id: number; status: string }) => void = () => {}
    decline.mockImplementation(() => new Promise((r) => { resolveDecline = r }))
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを辞退' }))
    const dialog = await screen.findByRole('dialog')
    const confirm = within(dialog).getByRole('button', { name: '辞退する' })
    fireEvent.click(confirm)
    fireEvent.click(confirm)
    await waitFor(() => expect(decline).toHaveBeenCalledTimes(1))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: '辞退する' })).toBeDisabled()
    resolveDecline({ id: 1, status: 'declined' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('辞退を確定すると decline を1回呼んでダイアログを閉じる（SOCAIAGENT-1008）', async () => {
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを辞退' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '辞退する' }))
    await waitFor(() => expect(decline).toHaveBeenCalledTimes(1))
    expect(decline).toHaveBeenCalledWith(1)
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('承諾済みの辞退では、企業の画面から見えなくなることを確認文に含める（SOCAIAGENT-1008）', async () => {
    list.mockResolvedValue({
      items: [{ ...scout(1, 'デモ株式会社'), status: 'accepted', contact_shared_at: '2026-12-12T10:00:00Z' }],
      total: 1,
      blocked_company_ids: [],
    })
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを辞退' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('承諾済みですが、辞退すると')
  })

  it('処理中の行は承諾と辞退を同時に押せない', async () => {
    let resolveAccept: (value: { id: number; status: string }) => void = () => {}
    accept.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveAccept = resolve
        }),
    )

    render(<PageContent />)
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'このスカウトを承諾' }))
    expect(accept).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByRole('button', { name: '承諾する' }))
    expect(accept).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('button', { name: '処理中…' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'このスカウトを辞退' })).not.toBeInTheDocument()
    expect(decline).not.toHaveBeenCalled()

    resolveAccept({ id: 1, status: 'accepted' })
    expect(await screen.findByText('承諾', { selector: '.MuiChip-label' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'このスカウトを承諾' })).not.toBeInTheDocument()
  })

  it('承諾に失敗した理由を確認ダイアログ内で読み上げ、再試行できる', async () => {
    accept.mockRejectedValueOnce(new UserFacingApiError('辞退したスカウトは承諾できません', 422))
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを承諾' }))
    const dialog = await screen.findByRole('dialog', { name: 'デモ株式会社への承諾' })
    fireEvent.click(within(dialog).getByRole('button', { name: '承諾する' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('辞退したスカウトは承諾できません')
    fireEvent.click(within(dialog).getByRole('button', { name: '承諾する' }))
    await waitFor(() => expect(accept).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('承諾の内部エラーは利用者向けのメッセージで表示する', async () => {
    accept.mockRejectedValueOnce(new Error('internal error'))
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: 'このスカウトを承諾' }))
    const dialog = await screen.findByRole('dialog', { name: 'デモ株式会社への承諾' })
    fireEvent.click(within(dialog).getByRole('button', { name: '承諾する' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('承諾に失敗しました')
    expect(dialog).not.toHaveTextContent('internal error')
  })

  // スクリーンリーダーが何のダイアログかを読み上げられるよう、タイトルを名前にする（#2101）
  it('スカウトの本文とブロックの確認のダイアログは、タイトルが名前になる', async () => {
    render(<PageContent />)
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '内容を確認' }))
    expect(await screen.findByRole('dialog', { name: 'デモ株式会社からのスカウト' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'この企業をブロック' }))
    const blockDialog = await screen.findByRole('dialog', { name: 'この企業をブロックしますか' })
    expect(blockDialog).toHaveAccessibleDescription(
      'デモ株式会社からの新しいスカウトは届かなくなります。すでに届いている文面は履歴に残ります。ブロックは後から解除できません。',
    )
  })

  describe('ブロック中の企業の案内（SOCAIAGENT-1019）', () => {
    it('企業名で出し、ID は出さない', async () => {
      list.mockResolvedValue({
        items: [scout(1, 'デモ株式会社')],
        total: 1,
        blocked_company_ids: [12, 34],
        blocked_companies: [{ id: 12, name: 'サンプル株式会社' }, { id: 34, name: 'サンプル商事' }],
      })
      render(<PageContent />)
      const notice = await screen.findByText(/ブロック中の企業/)
      expect(notice).toHaveTextContent('ブロック中の企業: サンプル株式会社、サンプル商事。新しいスカウトは届きません。')
      expect(notice).not.toHaveTextContent('ID')
      expect(notice.textContent).not.toMatch(/12|34/)
    })

    it('企業名が空の企業は「退会した企業」と出す', async () => {
      list.mockResolvedValue({
        items: [],
        total: 0,
        blocked_company_ids: [12, 34],
        blocked_companies: [{ id: 12, name: '' }, { id: 34, name: 'サンプル商事' }],
      })
      render(<PageContent />)
      expect(await screen.findByText(/ブロック中の企業/)).toHaveTextContent(
        'ブロック中の企業: 退会した企業、サンプル商事。新しいスカウトは届きません。',
      )
    })

    it('企業名を受け取れない古い応答でも ID は出さず、ブロック中であることだけ伝える', async () => {
      list.mockResolvedValue({ items: [], total: 0, blocked_company_ids: [12] })
      render(<PageContent />)
      const notice = await screen.findByText(/ブロック中の企業/)
      expect(notice).toHaveTextContent('ブロック中の企業があります。新しいスカウトは届きません。')
      expect(notice.textContent).not.toMatch(/ID|12/)
    })

    it('ブロックがなければ案内を出さない', async () => {
      list.mockResolvedValue({ items: [scout(1, 'デモ株式会社')], total: 1, blocked_company_ids: [], blocked_companies: [] })
      render(<PageContent />)
      expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()
      expect(screen.queryByText(/ブロック中の企業/)).not.toBeInTheDocument()
    })

    it('ブロックすると、その企業の名前が案内に加わる', async () => {
      list.mockResolvedValue({
        items: [scout(1, 'デモ株式会社')],
        total: 1,
        blocked_company_ids: [12],
        blocked_companies: [{ id: 12, name: 'サンプル商事' }],
      })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: 'この企業をブロック' }))
      const dialog = await screen.findByRole('dialog', { name: 'この企業をブロックしますか' })
      expect(dialog).toHaveTextContent('ブロックは後から解除できません。')
      fireEvent.click(within(dialog).getByRole('button', { name: 'ブロックする' }))
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
      expect(blockCompany).toHaveBeenCalledWith(8)
      expect(screen.getByText(/ブロック中の企業/)).toHaveTextContent(
        'ブロック中の企業: サンプル商事、デモ株式会社。新しいスカウトは届きません。',
      )
    })
  })

  it('スカウトが0件のとき理由と次の操作を表示する（SOCAIAGENT-401）', async () => {
    list.mockResolvedValueOnce({ items: [], total: 0, blocked_company_ids: [] })

    render(<PageContent />)

    expect(await screen.findByText('届いているスカウトはまだありません')).toBeInTheDocument()
    expect(
      screen.getByText('企業が送るとここに表示されます。公開設定はプロフィールから変更できます。'),
    ).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '公開設定を確認' })).toHaveAttribute('href', '/profile')
  })

  // SOCAIAGENT-810: ルートの loading.tsx と同じ表示にし、読み込みの表示が途中で切り替わらないようにする
  it('一覧を読み込んでいる間は、ルートの読み込み中と同じ見出しと Skeleton を出す', async () => {
    let resolve!: (v: unknown) => void
    list.mockImplementation(() => new Promise((r) => (resolve = r)))
    render(<PageContent />)
    expect(screen.getByRole('status', { name: 'スカウトを読み込み中...' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1, name: '受け取ったスカウト' })).toBeInTheDocument()
    resolve({ items: [scout(1, 'デモ株式会社')], total: 1, blocked_company_ids: [] })
    expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: 'スカウトを読み込み中...' })).not.toBeInTheDocument()
  })

  describe('メールアドレス開示の同意（SOCAIAGENT-897）', () => {
    beforeEach(() => {
      list.mockResolvedValue({
        items: [{ ...scout(1, 'デモ株式会社'), contact_shared_at: null }],
        total: 1,
        blocked_company_ids: [],
        contact_share_enabled: true,
      })
    })

    it('同意欄は既定でオフ。チェックして承諾すると share_email=true で送り、開示済みを表示する', async () => {
      accept.mockResolvedValue({ id: 1, status: 'accepted', contact_shared_at: '2026-12-12T10:00:00Z' })
      render(<PageContent />)
      expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: 'このスカウトを承諾' }))
      const dialog = await screen.findByRole('dialog', { name: 'デモ株式会社への承諾' })
      expect(dialog).toHaveTextContent('開示した後は取り消せません')
      expect(dialog).toHaveTextContent('辞退・ブロック・公開設定をオフにすると、この企業の画面には表示されなくなります')
      const checkbox = screen.getByRole('checkbox', { name: /デモ株式会社にメールアドレスを開示する/ })
      expect(checkbox).not.toBeChecked()
      expect(accept).not.toHaveBeenCalled()

      fireEvent.click(checkbox)
      fireEvent.click(screen.getByRole('button', { name: '承諾する' }))
      await waitFor(() => expect(accept).toHaveBeenCalledWith(1, true))
      // 公開設定オフ・ブロックで企業に出なくなるため、「開示中」と断定せず条件付きで伝える
      expect(
        await screen.findByText(
          /メールアドレスの開示に同意済み.*公開設定がオンで、この企業をブロックしていない間だけ、企業の画面に表示されます/,
        ),
      ).toBeInTheDocument()
      expect(screen.queryByText(/開示中/)).not.toBeInTheDocument()
    })

    it('チェックしないで承諾すると share_email=false で送り、開示済みとは出さない', async () => {
      accept.mockResolvedValue({ id: 1, status: 'accepted', contact_shared_at: null })
      render(<PageContent />)
      expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: 'このスカウトを承諾' }))
      fireEvent.click(await screen.findByRole('button', { name: '承諾する' }))
      await waitFor(() => expect(accept).toHaveBeenCalledWith(1, false))
      expect(await screen.findByText('承諾', { selector: '.MuiChip-label' })).toBeInTheDocument()
      expect(screen.queryByText(/メールアドレスを開示中/)).not.toBeInTheDocument()
    })

    it('同意したのに開示されなかったときは、理由を断定せず開示していないことを伝える', async () => {
      accept.mockResolvedValue({ id: 1, status: 'accepted', contact_shared_at: null })
      render(<PageContent />)
      expect(await screen.findByText('デモ株式会社')).toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: 'このスカウトを承諾' }))
      fireEvent.click(await screen.findByRole('checkbox', { name: /メールアドレスを開示する/ }))
      fireEvent.click(screen.getByRole('button', { name: '承諾する' }))
      expect(await screen.findByText('承諾しました。メールアドレスは開示されていません。')).toBeInTheDocument()
    })

    it('辞退したスカウトの開示記録は「開示中」と出さず、企業に表示されないことを伝える', async () => {
      list.mockResolvedValue({
        items: [{ ...scout(1, 'デモ株式会社'), status: 'declined', contact_shared_at: '2026-12-12T10:00:00Z' }],
        total: 1,
        blocked_company_ids: [],
        contact_share_enabled: true,
      })
      render(<PageContent />)
      expect(await screen.findByText(/過去にメールアドレスを開示した記録があります（現在はこの企業に表示されません）/)).toBeInTheDocument()
      expect(screen.queryByText(/開示中/)).not.toBeInTheDocument()
    })

    it('機能が無効なら、承諾済みでも「開示中」と出さない', async () => {
      list.mockResolvedValue({
        items: [{ ...scout(1, 'デモ株式会社'), status: 'accepted', contact_shared_at: '2026-12-12T10:00:00Z' }],
        total: 1,
        blocked_company_ids: [],
        contact_share_enabled: false,
      })
      render(<PageContent />)
      expect(await screen.findByText(/過去にメールアドレスを開示した記録があります/)).toBeInTheDocument()
      expect(screen.queryByText(/開示中/)).not.toBeInTheDocument()
    })

    it('開示した企業をブロックするときは、メールアドレスも表示されなくなることを伝える', async () => {
      list.mockResolvedValue({
        items: [{ ...scout(1, 'デモ株式会社'), status: 'accepted', contact_shared_at: '2026-12-12T10:00:00Z' }],
        total: 1,
        blocked_company_ids: [],
        contact_share_enabled: true,
      })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: 'この企業をブロック' }))
      const dialog = await screen.findByRole('dialog', { name: 'この企業をブロックしますか' })
      expect(dialog).toHaveTextContent('開示したメールアドレスも、この企業の画面には表示されなくなります')
    })
  })
})
