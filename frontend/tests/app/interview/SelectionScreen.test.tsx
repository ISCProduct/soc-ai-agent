/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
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

  function renderScreen(
    overrides: Partial<React.ComponentProps<typeof SelectionScreen>> = {},
  ) {
    const setSelectedPosition = jest.fn()
    render(
      <SelectionScreen
        user={user}
        onBack={noop}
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

  it('最小限の props でステップタイトルと企業名を表示する', () => {
    renderScreen()

    expect(screen.getByText('IT業界キャリアエージェント')).toBeInTheDocument()
    expect(screen.getByText('企業未選択')).toBeInTheDocument()
    expect(screen.getAllByText(POSITIONS[0].title).length).toBeGreaterThan(0)
  })

  it('面接傾向の取得失敗を表示して再試行できる', () => {
    const retry = jest.fn()
    renderScreen({
      interviewCompany: { id: 1, name: 'テスト株式会社' },
      hintsError: '企業の面接傾向を取得できませんでした',
      onRetryHints: retry,
    })

    expect(screen.getByRole('alert')).toHaveTextContent('面接は開始できます')
    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    expect(retry).toHaveBeenCalledTimes(1)
  })

  it('企業面接ヒントの取得中でも面接を開始できる', () => {
    renderScreen({
      interviewCompany: { id: 1, name: 'テスト株式会社' },
      hintsLoading: true,
    })

    expect(screen.getByRole('button', { name: '面接を開始する' })).toBeEnabled()
    expect(screen.getByText('企業情報を読み込み中...')).toBeInTheDocument()
  })

  it('職種カードをキーボード（Enter）で選択できる', () => {
    const { setSelectedPosition } = renderScreen()
    const radios = screen.getAllByRole('radio')
    expect(radios.length).toBeGreaterThan(1)

    fireEvent.keyDown(radios[1], { key: 'Enter' })
    expect(setSelectedPosition).toHaveBeenCalled()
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

    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ companies: [registered] }),
    }) as unknown as typeof fetch

    renderScreen({
      companySearch: '開始前解決株式会社',
      interviewCompany: { id: 0, name: '開始前解決株式会社' },
      allCompanies: [],
      setInterviewCompany,
      onStartInterview,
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
  })

  // #2219: 以前は企業名の入力欄が outline を消し、薄い影だけだった。職種カードは太さ 2px 固定だった
  it('企業名の入力欄と職種カードは、フォーカスの枠を消さず、表示設定に追従する太さで描く', () => {
    renderScreen()
    const input = screen.getByPlaceholderText(/企業名を入力/)
    expect(getComputedStyle(input).outline).not.toBe('none')
    expect(focusVisibleOutline(input)).toContain('var(--ui-focus-width')
    expect(focusVisibleOutline(screen.getAllByRole('radio')[0])).toContain('var(--ui-focus-width')
  })
})
