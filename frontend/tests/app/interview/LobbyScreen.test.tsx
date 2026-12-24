/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import LobbyScreen from '@/app/interview/components/LobbyScreen'
import { RESUME_REFERENCE_NOTICE } from '@/app/interview/resumeNotice'

describe('LobbyScreen', () => {
  const noop = () => {}

  function renderScreen(overrides: Partial<React.ComponentProps<typeof LobbyScreen>> = {}) {
    return render(
      <LobbyScreen
        userName="テストユーザー"
        companyName="テスト株式会社"
        positionTitle="SE"
        interviewCompany={{ id: 1, name: 'テスト株式会社', industry: 'IT' }}
        fromMatchingResults={false}
        lobbyPermissionError={null}
        onRetryPermissions={noop}
        micEnabled={true}
        cameraEnabled={true}
        onToggleMic={noop}
        onToggleCamera={noop}
        lobbyVideoRef={{ current: null }}
        lobbyStream={null}
        micId=""
        cameraId=""
        speakerId=""
        onSelectMic={noop}
        onSelectCamera={noop}
        onSelectSpeaker={noop}
        onBack={noop}
        consentGiven={false}
        onConsentChange={noop}
        onJoin={noop}
        {...overrides}
      />,
    )
  }

  // SOCAIAGENT-1088: 質問数は開始後にサーバーが決め、深掘りで増えるので、開始前は件数を出さない
  it('見出し・企業名／職種と、質問数が回答で変わることを表示し、固定の質問数は出さない', () => {
    renderScreen()

    expect(screen.getByText('面接の準備ができました')).toBeInTheDocument()
    expect(screen.getByText('テスト株式会社 ／ SE')).toBeInTheDocument()
    expect(screen.getByText(/最大\d+分・質問数は回答に応じて変わります/)).toBeInTheDocument()
    expect(screen.queryByText(/質問\d+問/)).toBeNull()
  })

  it('未同意だと「面接を始める」は押せない', () => {
    const onJoin = jest.fn()
    renderScreen({ onJoin })

    const button = screen.getByRole('button', { name: '面接を始める' })
    expect(button).toBeDisabled()
    fireEvent.click(button)
    expect(onJoin).not.toHaveBeenCalled()
  })

  it('同意のチェックは onConsentChange に伝わる', () => {
    const onConsentChange = jest.fn()
    renderScreen({ onConsentChange })

    fireEvent.click(screen.getByRole('checkbox'))
    expect(onConsentChange).toHaveBeenCalledWith(true)
  })

  it('同意済みなら押せて onJoin が呼ばれる', () => {
    const onJoin = jest.fn()
    renderScreen({ consentGiven: true, onJoin })

    fireEvent.click(screen.getByRole('button', { name: '面接を始める' }))
    expect(onJoin).toHaveBeenCalledTimes(1)
  })

  it('「練習内容を変える」と「戻る」は onBack を呼ぶ', () => {
    const onBack = jest.fn()
    renderScreen({ onBack })

    fireEvent.click(screen.getByRole('button', { name: '練習内容を変える' }))
    expect(screen.getByRole('link', { name: 'AI面接練習' })).toHaveAttribute('href', '/')
    fireEvent.click(screen.getByRole('button', { name: '企業・職種の選択へ戻る' }))
    expect(onBack).toHaveBeenCalledTimes(2)
  })

  it('「詳しく見る」で同意内容が開閉する', () => {
    renderScreen()

    const toggle = screen.getByRole('button', { name: '詳しく見る' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(screen.getByRole('button', { name: '閉じる' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('今回の目標は値があるときだけ出す', () => {
    const { unmount } = renderScreen()
    expect(screen.queryByText('今回の目標')).toBeNull()
    unmount()

    renderScreen({ focusGoal: { text: '経験に数字を入れて話す' } })
    expect(screen.getByText('今回の目標')).toBeInTheDocument()
    expect(screen.getByText('経験に数字を入れて話す')).toBeInTheDocument()
  })

  it('未登録企業は警告を出す', () => {
    renderScreen({ interviewCompany: { id: 0, name: '未登録会社' } })
    expect(screen.getByText('カスタム質問・深掘りは無効です')).toBeInTheDocument()
  })

  it('マイク／カメラの切替は状態を文言と aria-pressed で示す', () => {
    const onToggleMic = jest.fn()
    renderScreen({ micEnabled: false, onToggleMic })

    const mic = screen.getByRole('button', { name: /マイク.*現在オフ/ })
    expect(mic).toHaveAttribute('aria-pressed', 'false')
    expect(mic).toHaveTextContent('マイク オフ')
    fireEvent.click(mic)
    expect(onToggleMic).toHaveBeenCalled()
  })

  it('許可エラー時もエラーと再試行を表示し、video 要素を残す', () => {
    const onRetryPermissions = jest.fn()
    const { container } = renderScreen({
      lobbyPermissionError: 'カメラへのアクセスが拒否されました。',
      onRetryPermissions,
    })

    expect(screen.getByRole('alert')).toHaveTextContent('カメラへのアクセスが拒否されました')
    fireEvent.click(screen.getByRole('button', { name: /再試行/ }))
    expect(onRetryPermissions).toHaveBeenCalled()
    expect(container.querySelector('video')).not.toBeNull()
  })

  // #1058: リンク風の見た目だけで押しても何も起きない項目を置いていた。
  // 「実在するページだけを本物のリンクで出す」を守れているかを見る。
  it('フッターには実在するページへのリンクだけが出る', () => {
    renderScreen()

    const footer = screen.getByRole('contentinfo')
    const links = Array.from(footer.querySelectorAll('a'))
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/terms', '/privacy'])
    expect(footer.textContent).not.toContain('ヘルプ')
  })

  // #2219: カメラの枠は暗い面で、オン/オフのボタンが載るので、フォーカスの枠を明るい色にする印を付ける
  it('カメラの枠に暗い面の印（data-surface="night"）を付け、カメラ・マイクのボタンはその中にある', () => {
    renderScreen()
    for (const name of [/カメラをオン\/オフする/, /マイクをオン\/オフする/]) {
      expect(screen.getByRole('button', { name }).closest('[data-surface="night"]')).not.toBeNull()
    }
    // 明るい面（戻るボタン）には付けない
    expect(screen.getByRole('button', { name: '企業・職種の選択へ戻る' }).closest('[data-surface="night"]')).toBeNull()
  })

  // #2274: 履歴書の参照は表示し、参照しない選択を置く
  it('履歴書の参照は visible のときだけ表示する', () => {
    const { unmount } = renderScreen()
    expect(screen.queryByTestId('resume-reference-notice')).not.toBeInTheDocument()
    unmount()

    renderScreen({ resumeReferenceVisible: true, resumeReference: true })
    expect(screen.getByTestId('resume-reference-notice')).toHaveTextContent(RESUME_REFERENCE_NOTICE)
    expect(screen.getByRole('checkbox', { name: /履歴書を質問づくりに使う/ })).toBeChecked()
  })

  it('履歴書の参照のチェックを外すと onResumeReferenceChange(false) が呼ばれる', () => {
    const onResumeReferenceChange = jest.fn()
    renderScreen({ resumeReferenceVisible: true, resumeReference: true, onResumeReferenceChange })
    fireEvent.click(screen.getByRole('checkbox', { name: /履歴書を質問づくりに使う/ }))
    expect(onResumeReferenceChange).toHaveBeenCalledWith(false)
  })
})
