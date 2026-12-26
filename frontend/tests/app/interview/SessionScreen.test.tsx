/**
 * @jest-environment jsdom
 */
import { useLayoutEffect } from 'react'
import { act, fireEvent, render, screen, within } from '@testing-library/react'

import SessionScreen from '@/app/interview/components/SessionScreen'
import { TURN_FAILED_MESSAGE } from '@/app/interview/components/session/NoticeBanners'
import { UTTERANCE_SAVE_FAILED_MESSAGE } from '@/app/interview/utteranceSave'
import { setInterviewSessionActive, useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { useHandsFreeVad } from '@/app/interview/hooks/useHandsFreeVad'
import { renderHook } from '@testing-library/react'

// 印を立てる時点を確かめるため、実装はそのままに呼び出しだけ記録する
jest.mock('@/app/interview/sessionChrome', () => {
  const actual = jest.requireActual('@/app/interview/sessionChrome')
  return { ...actual, setInterviewSessionActive: jest.fn(actual.setInterviewSessionActive) }
})

describe('SessionScreen', () => {
  const noop = () => {}

  function screenElement(
    overrides: Partial<React.ComponentProps<typeof SessionScreen>> = {},
  ) {
    return (
      <SessionScreen
        status="connected"
        companyName="テスト株式会社"
        userName="テストユーザー"
        isActive={true}
        isConnected={true}
        remainingSeconds={600}
        sessionWarningShown={false}
        currentQuestionIndex={1}
        totalQuestionCount={8}
        questionProgress={0}
        questionRemainingSeconds={180}
        questionRemainingLabel="あと3分で次の質問へ"
        isDeepeningQuestion={false}
        questionCategory={null}
        avatarGender="male"
        aiLevel={0}
        aiSpeaking={false}
        cameraEnabled={true}
        captionsVisible={true}
        handsFreeMode={false}
        utterances={[]}
        partialAi=""
        partialUser=""
        isRecording={false}
        turnPending={false}
        errorMessage={null}
        sessionVideoCallbackRef={noop}
        transcriptEndRef={{ current: null }}
        consentDialog={null}
        onToggleCamera={noop}
        onToggleCaptions={noop}
        onToggleHandsFree={noop}
        onStartRecording={noop}
        onStopRecording={noop}
        onJoin={noop}
        onStop={noop}
        {...overrides}
      />
    )
  }

  function renderScreen(overrides: Partial<React.ComponentProps<typeof SessionScreen>> = {}) {
    return render(screenElement(overrides))
  }

  it('面接官の名札を表示する', () => {
    renderScreen()
    expect(screen.getByText('テスト株式会社 面接官')).toBeInTheDocument()
  })

  it('status=connecting の場合は接続中オーバーレイを表示する', () => {
    renderScreen({ status: 'connecting', isConnected: false })
    expect(screen.getByText('接続中...')).toBeInTheDocument()
  })

  it('接続中に回答の送信が失敗したら警告を出し、接続エラーのときは出さない', () => {
    const { unmount } = renderScreen({ turnFailed: true })
    expect(screen.getByText(TURN_FAILED_MESSAGE)).toBeInTheDocument()
    unmount()
    renderScreen({ status: 'error', isConnected: false, turnFailed: true, errorMessage: '接続に失敗しました' })
    expect(screen.getByText('接続に失敗しました')).toBeInTheDocument()
    expect(screen.queryByText(TURN_FAILED_MESSAGE)).not.toBeInTheDocument()
  })

  it('エラー時はメッセージと「再接続する」を出し、押すと onJoin が呼ばれる', () => {
    const onJoin = jest.fn()
    renderScreen({ status: 'error', isConnected: false, errorMessage: '接続に失敗しました', onJoin })
    expect(screen.getByText('接続に失敗しました')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '再接続する' }))
    expect(onJoin).toHaveBeenCalledTimes(1)
  })

  it('接続済みの場合は「話す」ボタンを表示し、押すと録音を始める', () => {
    const onStartRecording = jest.fn()
    renderScreen({ onStartRecording })
    fireEvent.click(screen.getByRole('button', { name: '話す' }))
    expect(onStartRecording).toHaveBeenCalledTimes(1)
  })

  it('録音中は「話し終わった」になり、押すと録音を止める', () => {
    const onStopRecording = jest.fn()
    renderScreen({ isRecording: true, onStopRecording })
    expect(screen.queryByRole('button', { name: '話す' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '話し終わった' }))
    expect(onStopRecording).toHaveBeenCalledTimes(1)
  })

  it('面接官が話している間は録音ボタンを押せない', () => {
    renderScreen({ aiSpeaking: true })
    expect(screen.getByRole('button', { name: '質問を聞いています' })).toBeDisabled()
  })

  it('接続中の失敗は、何が起きたかと次の操作が分かる文で出す', () => {
    renderScreen({ errorMessage: '次の質問の準備ができませんでした。もう一度お試しください。' })
    expect(screen.getByRole('alert')).toHaveTextContent('次の質問の準備ができませんでした。もう一度お試しください。')
  })

  it('質問が途中で切れたら再試行を出し、話すボタンは押せない', () => {
    const onRetryQuestion = jest.fn()
    renderScreen({ questionCutOff: true, onRetryQuestion })
    expect(screen.getByRole('alert')).toHaveTextContent('面接官の質問を最後まで聞けませんでした。もう一度質問を聞いてください。')
    expect(screen.getByRole('button', { name: '質問をやり直せます' })).toBeDisabled()
    expect(screen.queryByText('あなたの番です。準備ができたら「話す」を押してください')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '質問をもう一度聞く' }))
    expect(onRetryQuestion).toHaveBeenCalledTimes(1)
  })

  it('再試行の処理中は、質問をもう一度聞くボタンを押せない', () => {
    const onRetryQuestion = jest.fn()
    renderScreen({ questionCutOff: true, turnPending: true, onRetryQuestion })
    const retry = screen.getByRole('button', { name: '質問をもう一度聞く' })
    expect(retry).toBeDisabled()
    fireEvent.click(retry)
    expect(onRetryQuestion).not.toHaveBeenCalled()
  })

  it('字幕を非表示にしても割り込みの案内と全文の記録を表示できる', () => {
    const onToggle = jest.fn()
    const question = '学んだことを、具体的な事例とともに教えてください。'
    renderScreen({
      aiSpeaking: true,
      canBargeIn: true,
      captionsVisible: false,
      utterances: [{ role: 'ai', text: question }],
      bargeIn: { enabled: true, status: 'ready', onToggle },
    })
    expect(screen.getByText('話し始めると回答できます')).toBeVisible()
    expect(screen.queryByText(question)).not.toBeInTheDocument()
    const toggle = screen.getByRole('switch', { name: '読み上げ中の割り込み' })
    expect(toggle).toBeChecked()
    fireEvent.click(toggle)
    expect(onToggle).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('button', { name: '記録' }))
    expect(screen.getByText(question)).toBeVisible()
  })

  it.each(['音声', '文字'])('割り込み録音の失敗後に%sで回答し直すと、送信中と次の質問では通常の割り込み不可の案内になる', async (answerMode) => {
    const worklet = {
      port: { onmessage: null, close: jest.fn() },
      onprocessorerror: null as (() => void) | null,
      disconnect: jest.fn(),
    }
    const originalWorklet = Object.getOwnPropertyDescriptor(globalThis, 'AudioWorkletNode')
    Object.defineProperty(globalThis, 'AudioWorkletNode', {
      configurable: true,
      value: jest.fn(() => worklet),
    })
    const raf = jest.spyOn(window, 'requestAnimationFrame').mockReturnValue(1)
    const audioContextRef = { current: {
      sampleRate: 16000,
      createMediaStreamSource: () => ({ connect: noop, disconnect: noop }),
      createAnalyser: () => ({ fftSize: 512 }),
      audioWorklet: { addModule: () => Promise.resolve() },
    } as unknown as AudioContext }
    const streamRef = { current: { getAudioTracks: () => [{}] } as unknown as MediaStream }
    const isRecordingRef = { current: false }
    const turnPendingRef = { current: false }
    const aiSpeakingRef = { current: false }
    const playingQuestionRef = { current: null }
    const stoppingRef = { current: false }
    const failed = '割り込み録音に失敗しました。「話す」を押して回答し直してください。'
    const unavailable = 'この環境では割り込めません。読み上げが終わったら「話す」を押してください。'

    function Screen({ isRecording = false, turnPending = false, aiSpeaking = false }) {
      const status = useHandsFreeVad({
        enabled: false, bargeInEnabled: true, bargeInSupported: true, status: 'connected', audioContextRef, streamRef,
        isRecording, turnPending, isRecordingRef, turnPendingRef, aiSpeakingRef, playingQuestionRef,
        stoppingRef, micEnabled: true, startRecording: noop, startBargeInRecording: () => true,
        discardBargeInRecording: () => true, stopRecording: noop, discardRecording: noop,
      })
      return screenElement({
        isRecording, turnPending, aiSpeaking, bargeIn: { enabled: true, status, onToggle: noop },
      })
    }

    const { rerender, unmount } = render(<Screen />)
    try {
      await act(async () => {})
      expect(worklet.onprocessorerror).not.toBeNull()
      act(() => { worklet.onprocessorerror?.() })
      expect(screen.getByText(failed)).toBeVisible()
      const toggle = screen.getByRole('switch', { name: '読み上げ中の割り込み' })
      expect(toggle).toBeDisabled()

      if (answerMode === '音声') {
        rerender(<Screen isRecording />)
        expect(screen.queryByText(failed)).not.toBeInTheDocument()
      }
      rerender(<Screen turnPending />)
      expect(screen.queryByText(failed)).not.toBeInTheDocument()
      expect(screen.getByText(unavailable)).toBeVisible()
      rerender(<Screen aiSpeaking />)
      expect(screen.queryByText(failed)).not.toBeInTheDocument()
      expect(screen.getByText(unavailable)).toBeVisible()
      rerender(<Screen />)
      expect(screen.queryByText(failed)).not.toBeInTheDocument()
      expect(screen.getByText(unavailable)).toBeVisible()
      expect(toggle).toBeDisabled()
      expect(toggle).not.toBeChecked()
    } finally {
      unmount()
      raf.mockRestore()
      if (originalWorklet) Object.defineProperty(globalThis, 'AudioWorkletNode', originalWorklet)
      else Reflect.deleteProperty(globalThis, 'AudioWorkletNode')
    }
  })

  it('面接官が考えている間は録音ボタンを押せない', () => {
    renderScreen({ turnPending: true })
    expect(screen.getByRole('button', { name: '考えています' })).toBeDisabled()
  })

  it('終了ボタンは確認を挟み、確認して初めて onStop(false) が呼ばれる', () => {
    const onStop = jest.fn()
    renderScreen({ onStop })
    fireEvent.click(screen.getByRole('button', { name: '終了' }))
    expect(onStop).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog', { name: '面接を終了しますか？' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '終了してレポートを見る' }))
    expect(onStop).toHaveBeenCalledWith(false)
  })

  it('確認ダイアログで「面接を続ける」を選ぶと onStop は呼ばれない', () => {
    const onStop = jest.fn()
    renderScreen({ onStop })
    fireEvent.click(screen.getByRole('button', { name: '終了' }))
    fireEvent.click(screen.getByRole('button', { name: '面接を続ける' }))
    expect(onStop).not.toHaveBeenCalled()
  })

  it('transcriptEndRef が DOM に付く（useInterviewSession の自動スクロール先）', () => {
    const transcriptEndRef = { current: null as HTMLDivElement | null }
    renderScreen({ transcriptEndRef })
    expect(transcriptEndRef.current).toBeInstanceOf(HTMLDivElement)
  })

  it('自分の映像の video ref が付く', () => {
    const sessionVideoCallbackRef = jest.fn()
    renderScreen({ sessionVideoCallbackRef })
    expect(sessionVideoCallbackRef).toHaveBeenCalledWith(expect.any(HTMLVideoElement))
  })

  it('深掘り質問のときはその旨を表示する', () => {
    renderScreen({ isDeepeningQuestion: true })
    expect(screen.getByText('深掘り質問')).toBeInTheDocument()
  })

  it('字幕オフでも質問文だけを隠し、状況行は残す', () => {
    renderScreen({ captionsVisible: false, utterances: [{ role: 'ai', text: '強みは？' }] })
    expect(screen.queryByText('強みは？')).not.toBeInTheDocument()
    expect(screen.getByText(/あなたの番です/)).toBeInTheDocument()
  })

  // #1476: 保存に失敗したまま無言で面接が続くと、ユーザーは空のレポートを受け取るまで気づけない
  it('発話保存に失敗したら面接中でも警告を表示する', () => {
    renderScreen({ utteranceSaveFailed: true })

    expect(screen.getByText(UTTERANCE_SAVE_FAILED_MESSAGE)).toBeInTheDocument()
  })

  it('発話保存に失敗していなければ警告を出さない', () => {
    renderScreen()

    expect(screen.queryByText(UTTERANCE_SAVE_FAILED_MESSAGE)).not.toBeInTheDocument()
  })

  it('テキスト継続時は文字回答欄を出し、面接官発話中は送信できない', () => {
    const onSubmitTextAnswer = jest.fn()
    renderScreen({
      textContinueMode: true,
      voiceDegradeText: '面接官の音声を再生できません。',
      aiSpeaking: true,
      onSubmitTextAnswer,
    })
    expect(screen.getByText('面接官の音声を再生できません。')).toBeInTheDocument()
    expect(screen.getByLabelText('文字で回答')).toBeDisabled()
    expect(screen.getByRole('button', { name: '送信' })).toBeDisabled()
  })

  it('テキスト継続で待機中なら文字回答を送れる', () => {
    const onSubmitTextAnswer = jest.fn()
    renderScreen({ textContinueMode: true, onSubmitTextAnswer })
    const input = screen.getByLabelText('文字で回答')
    fireEvent.change(input, { target: { value: 'チームで開発しました' } })
    fireEvent.click(screen.getByRole('button', { name: '送信' }))
    expect(onSubmitTextAnswer).toHaveBeenCalledWith('チームで開発しました')
  })

  // #1569: セッション画面表示中は学生下部ナビを隠す。SelectionScreen/LobbyScreenと
  // 同一パス(/interview)のため、マウント中かどうかで判定する。
  it('マウント中はsetInterviewSessionActiveをtrueにし、アンマウントでfalseに戻す', () => {
    setInterviewSessionActive(false)
    const flag = renderHook(() => useInterviewSessionActive())
    expect(flag.result.current).toBe(false)

    const { unmount } = renderScreen()
    expect(flag.result.current).toBe(true)

    unmount()
    expect(flag.result.current).toBe(false)
  })

  // SOCAIAGENT-851: 学生画面の上部の帯（56px）は印を見て消える。描画の後に印を立てると、
  // 面接の開始直後に帯が1回だけ残り、100dvh の通話画面が下にずれてから戻る。
  it('描画の前（レイアウトの段階）にセッション中の印を立てる', () => {
    setInterviewSessionActive(false)
    const setFlag = jest.mocked(setInterviewSessionActive)
    setFlag.mockClear()
    let activatedBeforePaint = false
    function AfterSessionScreen() {
      useLayoutEffect(() => {
        activatedBeforePaint = setFlag.mock.calls.some(([active]) => active)
      }, [])
      return null
    }

    const { unmount } = render(<>{screenElement()}<AfterSessionScreen /></>)
    expect(activatedBeforePaint).toBe(true)
    unmount()
  })

  describe('現在の質問', () => {
    it('確定済みのAI発話を現在の質問として表示する', () => {
      renderScreen({ utterances: [{ role: 'ai', text: 'あなたの強みを教えてください' }] })
      expect(screen.getByText('あなたの強みを教えてください')).toBeInTheDocument()
    })

    it('読み上げ中(partialAi)があればそちらを優先して表示する', () => {
      renderScreen({ utterances: [{ role: 'ai', text: '前の質問' }], partialAi: '読み上げ中の質問です' })
      expect(screen.getByText('読み上げ中の質問です')).toBeInTheDocument()
      expect(screen.queryByText('前の質問')).not.toBeInTheDocument()
    })
  })

  describe('サイドパネル', () => {
    it('既定では閉じている', () => {
      renderScreen()
      expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    })

    it('「ヒント」でSTARの4項目を表示し、閉じるで消える', () => {
      renderScreen()
      fireEvent.click(screen.getByRole('button', { name: 'ヒント' }))
      const panel = screen.getByRole('complementary', { name: 'ヒント' })
      for (const label of ['状況', '課題', '行動', '結果']) expect(within(panel).getByText(label)).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
      expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    })

    it('「記録」でこれまでの質問・回答を表示する', () => {
      renderScreen({
        utterances: [{ role: 'ai', text: '1つ目の質問' }, { role: 'user', text: '1つ目の回答' }],
      })
      fireEvent.click(screen.getByRole('button', { name: '記録' }))
      const panel = screen.getByRole('complementary', { name: '会話の記録' })
      expect(within(panel).getByText('1つ目の質問')).toBeInTheDocument()
      expect(within(panel).getByText('1つ目の回答')).toBeInTheDocument()
    })

    it('開いているパネルのボタンをもう一度押すと閉じる', () => {
      renderScreen()
      fireEvent.click(screen.getByRole('button', { name: '記録' }))
      fireEvent.click(screen.getByRole('button', { name: '記録' }))
      expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    })
  })

  // #2219: 面接中の画面は暗い面なので、フォーカスの枠を明るい色にする印を、画面の外枠に付ける
  it('画面の外枠に暗い面の印（data-surface="night"）を付け、操作のボタンはその中にある', () => {
    renderScreen()
    const night = document.querySelector('[data-surface="night"]') as HTMLElement
    expect(night).not.toBeNull()
    expect(night).toContainElement(screen.getByRole('button', { name: /終了/ }))
  })
})
