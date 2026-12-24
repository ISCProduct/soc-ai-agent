/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { focusVisibleOutline } from '../../fixtures/focus-ring'
import SelectionScreen from '@/app/interview/components/SelectionScreen'
import { POSITIONS } from '@/app/interview/constants'
import type { User } from '@/lib/auth'

describe('SelectionScreen', () => {
  const user: User = { user_id: 1, name: 'テストユーザー' } as User
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  const noop = () => {}
  const noCompanies = async () => []

  function renderScreen(
    overrides: Partial<React.ComponentProps<typeof SelectionScreen>> = {},
  ) {
    const setSelectedPosition = jest.fn()
    render(
      <SelectionScreen
        user={user}
        interviewCompany={null}
        setInterviewCompany={noop}
        companySourceTab="db"
        setCompanySourceTab={noop}
        companySearch=""
        setCompanySearch={noop}
        allCompanies={[]}
        setAllCompanies={noop}
        companiesLoading={false}
        companiesLoadError={null}
        onRetryCompaniesLoad={noop}
        loadCompanies={noCompanies}
        webSearchResults={[]}
        setWebSearchResults={noop}
        webSearchLoading={false}
        webSearchError={null}
        onRetryWebSearch={noop}
        positionCategory="general"
        setPositionCategory={noop}
        selectedPosition={POSITIONS[0]}
        setSelectedPosition={setSelectedPosition}
        companyHints={null}
        hintsLoading={false}
        hintsError={null}
        onRetryHints={noop}
        questionDurationSeconds={180}
        onStartInterview={noop}
        {...overrides}
      />
    )
    return { setSelectedPosition }
  }

  it('登録企業のボタンは検索語を変えず、選択状態を読み上げる', () => {
    const setInterviewCompany = jest.fn()
    const setCompanySearch = jest.fn()
    const companies = [
      { id: 1, name: 'A社' },
      { id: 2, name: 'B社' },
    ]
    const { rerender } = render(
      <SelectionScreen
        user={user}
        interviewCompany={null}
        setInterviewCompany={setInterviewCompany}
        companySourceTab="db"
        setCompanySourceTab={noop}
        companySearch=""
        setCompanySearch={setCompanySearch}
        allCompanies={companies}
        setAllCompanies={noop}
        companiesLoading={false}
        companiesLoadError={null}
        onRetryCompaniesLoad={noop}
        loadCompanies={noCompanies}
        webSearchResults={[]}
        setWebSearchResults={noop}
        webSearchLoading={false}
        webSearchError={null}
        onRetryWebSearch={noop}
        positionCategory="general"
        setPositionCategory={noop}
        selectedPosition={POSITIONS[0]}
        setSelectedPosition={jest.fn()}
        companyHints={null}
        hintsLoading={false}
        hintsError={null}
        onRetryHints={noop}
        questionDurationSeconds={180}
        onStartInterview={noop}
      />,
    )
    expect(screen.getByLabelText('企業名')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'A社' }))
    expect(setInterviewCompany).toHaveBeenCalledWith({ id: 1, name: 'A社' })
    expect(setCompanySearch).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'B社' })).toHaveAttribute('aria-pressed', 'false')

    rerender(
      <SelectionScreen
        user={user}
        interviewCompany={{ id: 1, name: 'A社' }}
        setInterviewCompany={setInterviewCompany}
        companySourceTab="db"
        setCompanySourceTab={noop}
        companySearch=""
        setCompanySearch={setCompanySearch}
        allCompanies={companies}
        setAllCompanies={noop}
        companiesLoading={false}
        companiesLoadError={null}
        onRetryCompaniesLoad={noop}
        loadCompanies={noCompanies}
        webSearchResults={[]}
        setWebSearchResults={noop}
        webSearchLoading={false}
        webSearchError={null}
        onRetryWebSearch={noop}
        positionCategory="general"
        setPositionCategory={noop}
        selectedPosition={POSITIONS[0]}
        setSelectedPosition={jest.fn()}
        companyHints={null}
        hintsLoading={false}
        hintsError={null}
        onRetryHints={noop}
        questionDurationSeconds={180}
        onStartInterview={noop}
      />,
    )
    expect(screen.getByRole('button', { name: 'A社' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('検索欄を空にすると、入力から作った選択だけ外す', () => {
    const setInterviewCompany = jest.fn()
    renderScreen({
      companySearch: 'abc',
      interviewCompany: { id: 0, name: 'abc' },
      setInterviewCompany,
      allCompanies: [{ id: 2, name: 'B社' }],
    })
    fireEvent.change(screen.getByLabelText('企業名'), { target: { value: '' } })
    const updater = setInterviewCompany.mock.calls.at(-1)?.[0] as (prev: { id: number; name: string } | null) => unknown
    expect(updater({ id: 0, name: 'abc' })).toBeNull()
    expect(updater({ id: 0, name: '別名' })).toBeNull()
    expect(updater({ id: 5, name: 'abc' })).toBeNull()
    expect(updater({ id: 2, name: 'B社' })).toEqual({ id: 2, name: 'B社' })
  })

  it('検索語と違う企業を選んだあと、一覧が更新されても選択を検索語へ戻さない', () => {
    const setInterviewCompany = jest.fn()
    renderScreen({
      companySearch: 'abc',
      interviewCompany: { id: 2, name: 'B社' },
      setInterviewCompany,
      allCompanies: [{ id: 5, name: 'abc' }, { id: 2, name: 'B社' }],
    })
    const updater = setInterviewCompany.mock.calls.at(-1)?.[0] as (prev: { id: number; name: string } | null) => unknown
    expect(updater({ id: 2, name: 'B社' })).toEqual({ id: 2, name: 'B社' })
  })

  it('最小限の props でステップタイトルと企業名を表示する', () => {
    renderScreen()

    expect(screen.getByRole('link', { name: 'ホームへ戻る' })).toHaveAttribute('href', '/')
    expect(screen.getByRole('heading', { level: 1, name: '練習する企業・職種を選ぶ' })).toBeInTheDocument()
    expect(screen.queryByText('IT業界キャリアエージェント')).not.toBeInTheDocument()
    expect(screen.getByText('企業未選択')).toBeInTheDocument()
    expect(screen.getAllByText(POSITIONS[0].title).length).toBeGreaterThan(0)
  })

  // SOCAIAGENT-1088: 選んだ職種の固定の質問数は実際の数と違うので出さない
  it('所要時間欄は質問数が回答で変わることを表示し、固定の質問数は出さない', () => {
    renderScreen()

    expect(screen.getByText('質問数は回答に応じて変わります（1問あたり約3分）')).toBeInTheDocument()
    expect(screen.queryByText(/\d+問（/)).toBeNull()
  })

  it('面接傾向の取得失敗を表示して再試行できる', () => {
    const retry = jest.fn()
    renderScreen({
      interviewCompany: { id: 1, name: 'テスト株式会社' },
      hintsError: '企業の面接傾向を取得できませんでした',
      onRetryHints: retry,
    })

    expect(screen.getByRole('alert')).toHaveTextContent('面接は開始できます')
    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
    expect(retry).toHaveBeenCalledTimes(1)
  })

  it('企業面接ヒントの取得中でも面接を開始できる', () => {
    renderScreen({
      interviewCompany: { id: 1, name: 'テスト株式会社' },
      hintsLoading: true,
    })

    expect(screen.getByRole('button', { name: '面接を開始する' })).toBeEnabled()
    expect(screen.getByRole('status', { name: '企業情報を読み込み中...' })).toBeInTheDocument()
  })

  it('職種カードをキーボード（Enter）で選択できる', () => {
    const { setSelectedPosition } = renderScreen()
    const radios = screen.getAllByRole('radio')
    expect(radios.length).toBeGreaterThan(1)

    fireEvent.keyDown(radios[1], { key: 'Enter' })
    expect(setSelectedPosition).toHaveBeenCalled()
  })

  // #2215: 職種は WAI-ARIA の Radio Group の操作（矢印キーで移り、そのまま選ぶ）
  describe('職種の矢印キー操作', () => {
    const general = POSITIONS.filter((p) => p.category === 'general')
    // 面接の段階（SOCAIAGENT-853）も radio なので、応募職種の radiogroup の中だけを見る
    const positionRadios = () => within(screen.getByRole('radiogroup', { name: '応募職種' })).getAllByRole('radio')

    it('Tab で入るのは選んでいる職種だけ', () => {
      renderScreen({ selectedPosition: general[1] })
      const radios = positionRadios()
      expect(radios.map((r) => r.tabIndex)).toEqual(general.map((_, i) => (i === 1 ? 0 : -1)))
    })

    it('選んでいる職種がこの分類に無ければ、先頭の職種で Tab に入る', () => {
      const sier = POSITIONS.find((p) => p.category === 'sier')!
      renderScreen({ selectedPosition: sier })
      expect(positionRadios().map((r) => r.tabIndex)).toEqual(general.map((_, i) => (i === 0 ? 0 : -1)))
    })

    it.each(['ArrowDown', 'ArrowRight'])('%s で次の職種を選び、フォーカスも移す', (key) => {
      const { setSelectedPosition } = renderScreen({ selectedPosition: general[0] })
      const radios = positionRadios()
      fireEvent.keyDown(radios[0], { key })
      expect(setSelectedPosition).toHaveBeenCalledWith(general[1])
      expect(radios[1]).toHaveFocus()
    })

    it.each(['ArrowUp', 'ArrowLeft'])('先頭で %s を押すと、末尾の職種へ回る', (key) => {
      const { setSelectedPosition } = renderScreen({ selectedPosition: general[0] })
      const radios = positionRadios()
      fireEvent.keyDown(radios[0], { key })
      expect(setSelectedPosition).toHaveBeenCalledWith(general[general.length - 1])
      expect(radios[radios.length - 1]).toHaveFocus()
    })

    it('Home・End で先頭・末尾の職種へ移る', () => {
      const { setSelectedPosition } = renderScreen({ selectedPosition: general[1] })
      const radios = positionRadios()
      fireEvent.keyDown(radios[1], { key: 'End' })
      expect(setSelectedPosition).toHaveBeenLastCalledWith(general[general.length - 1])
      fireEvent.keyDown(radios[1], { key: 'Home' })
      expect(setSelectedPosition).toHaveBeenLastCalledWith(general[0])
      expect(radios[0]).toHaveFocus()
    })

    it('ほかのキー（Tab など）では選ばない', () => {
      const { setSelectedPosition } = renderScreen({ selectedPosition: general[0] })
      fireEvent.keyDown(positionRadios()[0], { key: 'Tab' })
      expect(setSelectedPosition).not.toHaveBeenCalled()
    })
  })

  // #2215: 検索結果は上下の矢印でフォーカスだけを移し、選ぶのは Enter / Space
  it('検索結果は上下の矢印でほかの結果へフォーカスを移し、矢印だけでは選ばない', () => {
    const setInterviewCompany = jest.fn()
    renderScreen({
      companySourceTab: 'web',
      companySearch: 'テスト',
      setInterviewCompany,
      webSearchResults: [
        { name: 'A社', description: '' },
        { name: 'B社', description: '' },
        { name: 'C社', description: '' },
      ],
    })
    const options = screen.getAllByRole('option')
    expect(options).toHaveLength(3)
    fireEvent.keyDown(options[0], { key: 'ArrowDown' })
    expect(options[1]).toHaveFocus()
    fireEvent.keyDown(options[1], { key: 'ArrowUp' })
    expect(options[0]).toHaveFocus()
    fireEvent.keyDown(options[0], { key: 'ArrowUp' })
    expect(options[2]).toHaveFocus()
    expect(setInterviewCompany).not.toHaveBeenCalled()

    fireEvent.keyDown(options[2], { key: 'Enter' })
    expect(setInterviewCompany).toHaveBeenCalledWith(expect.objectContaining({ name: 'C社' }))
  })

  it('企業一覧の取得失敗時はエラーと再試行を表示する', () => {
    const onRetry = jest.fn()
    renderScreen({
      companiesLoadError: '企業一覧の取得に失敗しました',
      onRetryCompaniesLoad: onRetry,
    })

    expect(screen.getByText('企業一覧の取得に失敗しました')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    expect(onRetry).toHaveBeenCalled()
  })

  it('取得成功かつ0件のときだけ登録企業が見つかりませんを表示する', () => {
    renderScreen({ allCompanies: [], companiesLoadError: null })
    expect(screen.getByText('登録企業が見つかりません')).toBeInTheDocument()
  })

  // WEB検索は外部APIを叩くぶん落ちやすい。失敗を0件と同じ見た目にすると、
  // 学生には「その企業は存在しない」と読めてしまう(#1447)。
  it('WEB検索の失敗時はエラーと再試行を出し、0件の文言は出さない', () => {
    const onRetry = jest.fn()
    renderScreen({
      companySourceTab: 'web',
      companySearch: 'サイボウズ',
      webSearchResults: [],
      webSearchError: '検索できませんでした。しばらくしてからもう一度お試しください。',
      onRetryWebSearch: onRetry,
    })

    expect(
      screen.getByText('検索できませんでした。しばらくしてからもう一度お試しください。'),
    ).toBeInTheDocument()
    expect(screen.queryByText('検索結果が見つかりません')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    expect(onRetry).toHaveBeenCalled()
  })

  it('WEB検索が成功して0件のときだけ検索結果が見つかりませんを表示する', () => {
    renderScreen({
      companySourceTab: 'web',
      companySearch: 'サイボウズ',
      webSearchResults: [],
      webSearchError: null,
    })
    expect(screen.getByText('検索結果が見つかりません')).toBeInTheDocument()
  })

  it('DB一覧に名前一致があるとき id:0 の仮選択を登録企業へ昇格する', () => {
    const setInterviewCompany = jest.fn((updater) => {
      if (typeof updater === 'function') {
        return updater({ id: 0, name: '登録株式会社' })
      }
      return updater
    })
    const registered = { id: 42, name: '登録株式会社', industry: 'IT' }

    renderScreen({
      companySearch: '登録株式会社',
      interviewCompany: { id: 0, name: '登録株式会社' },
      allCompanies: [registered],
      setInterviewCompany,
    })

    expect(setInterviewCompany).toHaveBeenCalled()
    const updater = setInterviewCompany.mock.calls[0][0]
    expect(typeof updater).toBe('function')
    expect(updater({ id: 0, name: '登録株式会社' })).toEqual(registered)
  })

  it('開始ボタン押下時に id:0 なら企業解決を確定してから進む', async () => {
    const onStartInterview = jest.fn()
    const setInterviewCompany = jest.fn((updater) => {
      if (typeof updater === 'function') {
        return updater({ id: 0, name: '開始前解決株式会社' })
      }
      return updater
    })
    const registered = { id: 7, name: '開始前解決株式会社' }

    const loadCompanies = jest.fn(async () => [registered])

    renderScreen({
      companySearch: '開始前解決株式会社',
      interviewCompany: { id: 0, name: '開始前解決株式会社' },
      allCompanies: [],
      setInterviewCompany,
      onStartInterview,
      loadCompanies,
    })

    fireEvent.click(screen.getByRole('button', { name: '面接を開始する' }))

    await waitFor(() => {
      expect(setInterviewCompany).toHaveBeenCalled()
      const updater = setInterviewCompany.mock.calls.find(
        (call) => typeof call[0] === 'function',
      )?.[0]
      expect(updater).toEqual(expect.any(Function))
      expect(updater({ id: 0, name: '開始前解決株式会社' })).toEqual(
        expect.objectContaining({ id: 7, name: '開始前解決株式会社' }),
      )
      expect(onStartInterview).toHaveBeenCalled()
    })
    // 一覧と同じ取得（loadCompanies）で解決する。名前解決のために別の fetch はしない（SOCAIAGENT-1032）
    expect(loadCompanies).toHaveBeenCalledWith('開始前解決株式会社')
  })

  // #2219: 以前は企業名の入力欄が outline を消し、薄い影だけだった。職種カードは太さ 2px 固定だった
  it('企業名の入力欄と職種カードは、フォーカスの枠を消さず、表示設定に追従する太さで描く', () => {
    renderScreen()
    const input = screen.getByPlaceholderText(/企業名を入力/)
    expect(getComputedStyle(input).outline).not.toBe('none')
    expect(focusVisibleOutline(input)).toContain('var(--ui-focus-width')
    expect(focusVisibleOutline(screen.getAllByRole('radio')[0])).toContain('var(--ui-focus-width')
  })

  // SOCAIAGENT-853: 企業の募集職種があれば応募職種の候補に出す。無ければ従来の候補だけ
  it('企業の募集職種を候補に出し、選ぶとその職種で練習する', () => {
    const { setSelectedPosition } = renderScreen({
      interviewCompany: { id: 3, name: 'A社' },
      companyPositions: [{ id: 11, title: '組込みエンジニア' }],
    })
    const group = screen.getByRole('radiogroup', { name: 'この企業の募集職種' })
    fireEvent.click(within(group).getByRole('radio', { name: '組込みエンジニア' }))
    expect(setSelectedPosition).toHaveBeenCalledWith(expect.objectContaining({ id: 'job-11', title: '組込みエンジニア' }))
    // 従来の候補も残す
    expect(screen.getByRole('radiogroup', { name: '応募職種' })).toBeInTheDocument()
  })

  it('募集職種が無い・取得中は、募集職種の候補を出さず従来どおり選べる', () => {
    renderScreen({ interviewCompany: { id: 3, name: 'A社' }, companyPositions: [] })
    expect(screen.queryByRole('radiogroup', { name: 'この企業の募集職種' })).not.toBeInTheDocument()
    expect(screen.getByRole('radiogroup', { name: '応募職種' })).toBeInTheDocument()
  })

  it('面接の段階を選べる。未選択は「指定しない」', () => {
    const setInterviewStage = jest.fn()
    renderScreen({ interviewStage: '', setInterviewStage })
    const group = screen.getByRole('radiogroup', { name: '面接の段階' })
    expect(within(group).getByRole('radio', { name: '指定しない' })).toBeChecked()
    fireEvent.click(within(group).getByRole('radio', { name: '二次面接' }))
    expect(setInterviewStage).toHaveBeenCalledWith('second')
  })

  it('予定から選んだ段階は、選ばれた状態で表示する', () => {
    renderScreen({ interviewStage: 'final' })
    const group = screen.getByRole('radiogroup', { name: '面接の段階' })
    expect(within(group).getByRole('radio', { name: '最終面接' })).toBeChecked()
  })

  // CodeRabbit 4903475485: 募集職種・予定の取得失敗を見せ、手で選べるまま再試行できる
  it('募集職種と予定の取得失敗を表示し、それぞれ再試行できる。手で選ぶこともできる', () => {
    const onRetryCompanyPositions = jest.fn()
    const onRetrySchedule = jest.fn()
    const setInterviewStage = jest.fn()
    renderScreen({
      interviewCompany: { id: 3, name: 'A社' },
      companyPositionsError: true,
      onRetryCompanyPositions,
      scheduleError: true,
      onRetrySchedule,
      setInterviewStage,
    })
    const alerts = screen.getAllByRole('alert')
    const positionsAlert = alerts.find((a) => a.textContent?.includes('募集職種を読み込めませんでした'))!
    const scheduleAlert = alerts.find((a) => a.textContent?.includes('予定を読み込めませんでした'))!
    fireEvent.click(within(positionsAlert).getByRole('button', { name: '再試行' }))
    fireEvent.click(within(scheduleAlert).getByRole('button', { name: '再試行' }))
    expect(onRetryCompanyPositions).toHaveBeenCalledTimes(1)
    expect(onRetrySchedule).toHaveBeenCalledTimes(1)
    fireEvent.click(within(screen.getByRole('radiogroup', { name: '面接の段階' })).getByRole('radio', { name: '一次面接' }))
    expect(setInterviewStage).toHaveBeenCalledWith('first')
    expect(screen.getByRole('radiogroup', { name: '応募職種' })).toBeInTheDocument()
  })
})
