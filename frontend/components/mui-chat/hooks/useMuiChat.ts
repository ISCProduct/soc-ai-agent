'use client'

import { useState, useRef, useEffect, useCallback } from 'react'
import { useRouter } from 'next/navigation'
import { sendChatMessage, getChatHistory, type ChatRequest, type ChatResponse } from '@/lib/api'
import type { ConsultIntent } from '@/lib/career-consult'
import { CHAT_TOO_LONG_MESSAGE, UserFacingApiError, gatewayErrorPath } from '@/lib/user-facing-error'
import { TermsConsentRequiredError, termsConsentPath } from '@/lib/terms'
import { authService } from '@/lib/auth'
import { buildResultsPath, getResultsSessionContext } from '@/lib/results-navigation'
import { buildChoiceOutgoingMessage, resolveChatOutgoingMessage } from '@/lib/chat-choices'
import {
  extractChoices,
  makeMessageId,
  INITIAL_GREETING,
  clearChatSessionOnEnd,
  readStoredJobCategoryId,
  writeStoredJobCategoryId,
  computeProgressTotals,
  historyToMessages,
  isHistoryCompletionMessage,
  findLastAssistantQuestionMessage,
  isValidationFeedbackMessage,
  isValidationTerminationMessage,
  CHAT_UNSENT_DRAFT_KEY,
  saveUnsentDraft,
  takeUnsentDraft,
} from '../utils'
import { useChatAutoScroll } from './useChatAutoScroll'
import type { Message, PhaseProgress, ProgressTotals, ChoiceOption } from '../types'

// 送れなかった文章のキー（#2213）。定義は utils.ts（ログアウトの消去と同じ場所）にあり、テスト向けにここからも出す
export { CHAT_UNSENT_DRAFT_KEY }

/**
 * MuiChat の状態・副作用・ハンドラを集約するフック。
 * UI はプレゼンテーショナルコンポーネント側へ委譲する。
 */
export function useMuiChat() {
  const router = useRouter()
  const [messages, setMessages] = useState<Message[]>([])
  const [input, setInput] = useState('')

  // 接続エラーで送れなかった文章があれば、入力欄へ戻す（自動では送り直さない。二重に送らないため）。
  // 書いた利用者と今の利用者が同じときだけ戻す（共用 PC で、前の学生の文章を次の学生に出さない）
  useEffect(() => {
    try {
      const draft = takeUnsentDraft(sessionStorage, authService.getStoredUser()?.user_id)
      if (draft) setInput(draft)
    } catch {
      // ストレージが使えなければ何もしない
    }
  }, [])
  const [isLoading, setIsLoading] = useState(false)
  const [analysisComplete, setAnalysisComplete] = useState(false)
  const [allPhasesCompleted, setAllPhasesCompleted] = useState(false)
  const [sessionId, setSessionId] = useState('')
  const [userId, setUserId] = useState<number>(0)
  const [questionCount, setQuestionCount] = useState(0)
  const [totalQuestions, setTotalQuestions] = useState(15)
  /** 判定の進み具合（サーバーの値）。まだ届いていなければ null で、質問数から出した割合を使う */
  const [judgmentPercent, setJudgmentPercent] = useState<number | null>(null)
  const [suggestProvisional, setSuggestProvisional] = useState(false)
  const [mounted, setMounted] = useState(false)
  const [showCompletionModal, setShowCompletionModal] = useState(false)
  const [showEndChatModal, setShowEndChatModal] = useState(false)
  const [showTerminationModal, setShowTerminationModal] = useState(false)
  const [otherChoiceActive, setOtherChoiceActive] = useState(false)
  const [selectedChoiceValue, setSelectedChoiceValue] = useState<string | null>(null)
  const [phaseProgresses, setPhaseProgresses] = useState<PhaseProgress[] | null>(null)
  const [historyLoadError, setHistoryLoadError] = useState<string | null>(null)
  const [historyRetrying, setHistoryRetrying] = useState(false)
  /**
   * 履歴の初回読み込み中。
   *
   * 履歴が0件でも挨拶メッセージを入れるので、messages が空なのはこの取得中だけ。
   * フラグが無かったため、その間は画面が空白のまま待たされていた。
   */
  const [historyLoading, setHistoryLoading] = useState(true)
  const [jobCategoryId, setJobCategoryId] = useState(0)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  // 一覧の ref とスクロール（動きを減らす設定への対応を含む）は専用フックへ。
  const { messagesEndRef, messagesAreaRef } = useChatAutoScroll(messages, isLoading)

  const progressTotals: ProgressTotals = computeProgressTotals({
    phases: phaseProgresses,
    questionCount,
    totalQuestions,
    judgmentPercent,
  })

  // セッション切れ(401)を検知した際、無効な認証情報を破棄してログイン画面へ戻す
  const redirectToLoginForExpiredSession = useCallback(() => {
    authService.logout()
    router.replace('/login')
  }, [router])

  const isSessionExpiredError = (error: unknown): boolean =>
    !(error instanceof TermsConsentRequiredError) && error instanceof UserFacingApiError && (error.status === 401 || error.status === 403)

  const redirectToTermsConsent = (error: TermsConsentRequiredError) => {
    if (!error.redirectHandled) router.replace(termsConsentPath(window.location.pathname + window.location.search, 'student'))
  }

  const applyHistoryOrGreeting = useCallback((history: Awaited<ReturnType<typeof getChatHistory>>) => {
    setHistoryLoadError(null)
    const restoredMessages = historyToMessages(history)
    if (restoredMessages.length > 0) {
      setMessages(restoredMessages)
      const userQuestionCount = restoredMessages.filter((msg) => msg.role === 'user').length
      setQuestionCount(userQuestionCount)

      const savedTotalQuestions = sessionStorage.getItem('totalQuestions')
      const restoredTotalQuestions = savedTotalQuestions ? parseInt(savedTotalQuestions) : 15
      setTotalQuestions(restoredTotalQuestions)
      const savedJudgment = sessionStorage.getItem('judgmentPercent')
      const restoredJudgment = savedJudgment !== null && savedJudgment !== '' ? Number(savedJudgment) : null
      if (restoredJudgment !== null && Number.isFinite(restoredJudgment)) {
        setJudgmentPercent(restoredJudgment)
      }
      const savedPhases = sessionStorage.getItem('phaseProgress')
      const restoredPhases: PhaseProgress[] | null = savedPhases
        ? (JSON.parse(savedPhases) as PhaseProgress[])
        : null
      if (Array.isArray(restoredPhases)) {
        setPhaseProgresses(restoredPhases)
      }

      setTimeout(() => {
        window.dispatchEvent(
          new CustomEvent('chatProgress', {
            detail: {
              messageCount: restoredMessages.length,
              questionCount: userQuestionCount,
              totalQuestions: restoredTotalQuestions,
              judgmentPercent: restoredJudgment,
              phases: restoredPhases,
            },
          }),
        )
      }, 100)

      const lastMessage = restoredMessages[restoredMessages.length - 1]
      if (isHistoryCompletionMessage(lastMessage?.content)) {
        setAnalysisComplete(true)
        setAllPhasesCompleted(true)
      }
      return
    }

    // 履歴 0 件（新規セッション）: 従来どおり挨拶表示
    setMessages([
      {
        id: '0',
        role: 'assistant',
        content: INITIAL_GREETING,
        timestamp: new Date(),
      },
    ])
  }, [])

  const loadChatHistory = useCallback(
    async (targetSessionId: string) => {
      setHistoryLoading(true)
      try {
        const history = await getChatHistory(targetSessionId)
        applyHistoryOrGreeting(history)
      } finally {
        // 失敗時も下ろす。下ろさないと、エラー表示の裏で Skeleton が残り続ける。
        setHistoryLoading(false)
      }
    },
    [applyHistoryOrGreeting],
  )

  const handleRetryHistoryLoad = async () => {
    if (!sessionId || historyRetrying) return
    setHistoryRetrying(true)
    try {
      await loadChatHistory(sessionId)
    } catch (error) {
      if (error instanceof TermsConsentRequiredError) {
        redirectToTermsConsent(error)
        return
      }
      if (isSessionExpiredError(error)) {
        redirectToLoginForExpiredSession()
        return
      }
      console.error('[MUI Chat] Failed to load history (retry):', error)
      setHistoryLoadError(
        '履歴の読み込みに失敗しました。通信状況を確認して、もう一度お試しください。',
      )
      setMessages([])
    } finally {
      setHistoryRetrying(false)
    }
  }

  useEffect(() => {
    setMounted(true)

    const initializeChat = async () => {
      // ユーザー情報を初期化
      const user = authService.getStoredUser()
      if (!user) {
        router.replace('/login')
        return
      }
      const currentUserId = user.user_id
      setUserId(currentUserId)

      // セッションIDの取得優先順位:
      // 1. localStorageから（履歴ページから選択した場合）
      // 2. sessionStorageから（ページリロード時の復元）
      // 3. 新規生成
      let storedSessionId = localStorage.getItem('currentSessionId')
      if (storedSessionId) {
        // localStorageから読み込んだ後は削除
        localStorage.removeItem('currentSessionId')
      } else {
        storedSessionId = sessionStorage.getItem('chatSessionId')
      }

      if (!storedSessionId) {
        storedSessionId = `session_${Date.now()}_${Math.random().toString(36).substring(7)}`
      }

      sessionStorage.setItem('chatSessionId', storedSessionId)
      setSessionId(storedSessionId)
      setJobCategoryId(readStoredJobCategoryId(storedSessionId))

      try {
        await loadChatHistory(storedSessionId)
      } catch (error) {
        if (error instanceof TermsConsentRequiredError) {
          redirectToTermsConsent(error)
          return
        }
        if (isSessionExpiredError(error)) {
          redirectToLoginForExpiredSession()
          return
        }
        console.error('[MUI Chat] Failed to load history:', error)
        // #569: 失敗時は挨拶ではなくエラー UI（再試行で復元）
        setHistoryLoadError(
          '履歴の読み込みに失敗しました。通信状況を確認して、もう一度お試しください。',
        )
        setMessages([])
      }
    }

    void initializeChat()
    // マウント時のみ初期化（loadChatHistory / router は安定参照）
  }, [])

  const handleSend = async (overrideMessage?: string, options?: { consultIntent?: ConsultIntent }) => {
    if (isLoading || !sessionId || !userId || historyLoadError) return

    // 分析完了後はメッセージ送信を無効化
    if (analysisComplete) {
      return
    }

    const lastAssistant = findLastAssistantQuestionMessage(messages)
    const currentChoices = lastAssistant ? extractChoices(lastAssistant.content) : []

    let messageText: string
    if (overrideMessage !== undefined) {
      // クイック選択など明示 override
      messageText = overrideMessage.trim()
    } else if (selectedChoiceValue && !otherChoiceActive) {
      messageText = buildChoiceOutgoingMessage(selectedChoiceValue, input)
    } else {
      messageText = resolveChatOutgoingMessage(input.trim(), currentChoices, otherChoiceActive)
    }

    if (!messageText) return

    const userMessage: Message = {
      id: makeMessageId(),
      role: 'user',
      content: messageText,
      timestamp: new Date(),
    }

    setMessages((prev) => [...prev, userMessage])
    setInput('')
    setOtherChoiceActive(false)
    setSelectedChoiceValue(null)
    setIsLoading(true)

    try {
      // バックエンドのAI機能を活用
      const chatRequest: ChatRequest = {
        user_id: userId,
        session_id: sessionId,
        message: messageText,
        industry_id: 1, // IT業界
        job_category_id: jobCategoryId,
        ...(options?.consultIntent ? { consult_intent: options.consultIntent } : {}),
      }

      const response: ChatResponse = await sendChatMessage(chatRequest)

      if (typeof response.job_category_id === 'number' && response.job_category_id > 0) {
        setJobCategoryId(response.job_category_id)
        writeStoredJobCategoryId(sessionId, response.job_category_id)
      }

      const assistantMessage: Message = {
        id: makeMessageId(),
        role: 'assistant',
        content: response.response || 'エラーが発生しました',
        timestamp: new Date(),
      }

      // 判定は構造化フィールドを先に見る。本文の文字列一致は、
      // 旧いバックエンドが is_terminated を返さない場合の保険として残す。
      // 目印は utils 側（VALIDATION_*_MARKERS）に寄せてある。
      const isValidationError = isValidationFeedbackMessage(response.response ?? '')

      const isTerminated =
        response.is_terminated === true ||
        isValidationTerminationMessage(response.response ?? '')

      setMessages((prev) => {
        const newMessages = [...prev, assistantMessage]

        // セッション終了の場合 - 専用モーダルを表示
        if (isTerminated) {
          setAnalysisComplete(true)
          setShowTerminationModal(true) // 終了専用モーダル
          return newMessages
        }

        // バリデーションエラーの場合は質問カウントを進めない
        if (!isValidationError) {
          // 質問カウントの更新
          const newCount = response.answered_questions ?? questionCount + 1
          setQuestionCount(newCount)
          const newTotalQuestions = response.total_questions ?? 15
          setTotalQuestions(newTotalQuestions)

          // 判定の進み具合（旧いバックエンドは返さないので、その間は質問数から出した割合のまま）
          const newJudgment = typeof response.judgment_percent === 'number' ? response.judgment_percent : null
          setJudgmentPercent(newJudgment)
          setSuggestProvisional(response.suggest_provisional === true)
          if (newJudgment !== null) sessionStorage.setItem('judgmentPercent', String(newJudgment))
          else sessionStorage.removeItem('judgmentPercent')

          // totalQuestionsをsessionStorageに保存
          sessionStorage.setItem('totalQuestions', String(newTotalQuestions))
          if (response.all_phases) {
            sessionStorage.setItem('phaseProgress', JSON.stringify(response.all_phases))
            setPhaseProgresses(response.all_phases)
          }

          // 進捗状況を親コンポーネントに通知（非同期で実行）
          setTimeout(() => {
            window.dispatchEvent(
              new CustomEvent('chatProgress', {
                detail: {
                  messageCount: newMessages.length,
                  questionCount: newCount,
                  totalQuestions: newTotalQuestions,
                  judgmentPercent: newJudgment,
                  phases: response.all_phases ?? null,
                },
              }),
            )
          }, 0)

          // **重要: バックエンドのis_completeのみを信頼**
          const allCompleted =
            response.all_phases?.every((phase) => {
              const required = phase.max_questions > 0 ? phase.max_questions : phase.min_questions
              return required > 0 && phase.valid_answers >= required
            }) ?? false

          const completionText =
            response.response?.includes('分析が完了しました') ||
            response.response?.includes('最適な企業をマッチング')
          if (response.is_complete === true && !completionText) {
            const completionMessage: Message = {
              id: makeMessageId(),
              role: 'assistant',
              content:
                '分析が完了しました！あなたに最適な企業をマッチングしました。「結果を見る」ボタンから詳細をご確認ください。',
              timestamp: new Date(),
            }
            newMessages.push(completionMessage)
          }

          if (response.is_complete === true) {
            setTimeout(() => {
              setAnalysisComplete(true)
              // 判定できたときの完了は、フェーズを消化していなくても「完了」として扱う
              setAllPhasesCompleted(allCompleted || response.is_complete === true)
              setShowCompletionModal(true)
            }, 300)
          } else {
            // 明示的にfalseを設定
            setAnalysisComplete(false)
            setAllPhasesCompleted(false)
          }
        } else {
          // バリデーションエラーの場合は質問カウントを進めないが、完了状態はリセット
          // バリデーションエラー後も質問を継続できるように、完了状態を解除
          setAnalysisComplete(false)
          setAllPhasesCompleted(false)
        }

        return newMessages
      })
    } catch (error) {
      if (error instanceof TermsConsentRequiredError) {
        try {
          saveUnsentDraft(sessionStorage, messageText, authService.getStoredUser()?.user_id)
        } catch {
          // ストレージが使えない場合も同意画面へ進む。
        }
        redirectToTermsConsent(error)
        return
      }
      if (isSessionExpiredError(error)) {
        redirectToLoginForExpiredSession()
        return
      }
      console.error('[MUI Chat] Backend error:', error)

      // "all phases completed"エラーの場合は分析完了として扱う
      const errorMessage = (error as Error).message
      if (errorMessage.includes('all phases completed')) {
        setAnalysisComplete(true)
        setAllPhasesCompleted(true)
        setShowCompletionModal(true)

        // 完了メッセージを表示
        const completionMessage: Message = {
          id: makeMessageId(),
          role: 'assistant',
          content:
            '分析が完了しました！あなたに最適な企業をマッチングしました。「結果を見る」ボタンから詳細をご確認ください。',
          timestamp: new Date(),
        }
        setMessages((prev) => [...prev, completionMessage])
      } else if (error instanceof UserFacingApiError && error.gateway) {
        // エラー画面へ移るとこの画面は外れ、入力欄を空にした文章が消える。502〜504 はバックエンドに届いていないことがあり、
        // 履歴にも残らないので、戻ったときに入力欄へ戻せるようタブの中だけに取っておく（#2213 のレビュー）
        try {
          saveUnsentDraft(sessionStorage, messageText, authService.getStoredUser()?.user_id)
        } catch {
          // ストレージが使えなければ諦める（送信の失敗の案内は、エラー画面が出す）
        }
        // 「元の画面に戻る」でこのページへ戻れるように、いまのパスを渡す（replace なので history.back では戻れない）
        router.replace(gatewayErrorPath(error.status, `${window.location.pathname}${window.location.search}`))
      } else if (error instanceof UserFacingApiError && error.message === CHAT_TOO_LONG_MESSAGE) {
        // 原因が分かる失敗は、汎用の文言にせず原因を出す（SOCAIAGENT-702）
        setMessages((prev) => [
          ...prev,
          { id: makeMessageId(), role: 'assistant', content: `${CHAT_TOO_LONG_MESSAGE}。短くしてもう一度送ってください。`, timestamp: new Date() },
        ])
      } else {
        const errorMsg: Message = {
          id: makeMessageId(),
          role: 'assistant',
          content: '送信に失敗しました。しばらくしてから再試行してください。',
          timestamp: new Date(),
        }
        setMessages((prev) => [...prev, errorMsg])
      }
    } finally {
      setIsLoading(false)
    }
  }

  const handleReset = () => {
    // すべての状態をクリア
    setMessages([])
    setAnalysisComplete(false)
    setQuestionCount(0)
    setTotalQuestions(15)
    setJudgmentPercent(null)
    setSuggestProvisional(false)
    sessionStorage.removeItem('judgmentPercent')

    // セッションIDも新しく生成
    const newSessionId = `session_${Date.now()}_${Math.random().toString(36).substring(7)}`
    setSessionId(newSessionId)
    sessionStorage.setItem('chatSessionId', newSessionId)
    setJobCategoryId(0)
    writeStoredJobCategoryId(newSessionId, 0)

    // 初回メッセージを再設定
    const initialMessage: Message = {
      id: '0',
      role: 'assistant',
      content: INITIAL_GREETING,
      timestamp: new Date(),
    }
    setMessages([initialMessage])
    localStorage.setItem('chatMessages', JSON.stringify([initialMessage]))

    // 進捗状況を親コンポーネントに通知（非同期で実行）
    setTimeout(() => {
      window.dispatchEvent(
        new CustomEvent('chatProgress', {
          detail: { messageCount: 1, questionCount: 0, totalQuestions: 15, judgmentPercent: null },
        }),
      )
    }, 0)
  }

  const handleEndChat = () => {
    setShowEndChatModal(true)
  }

  const handleConfirmEndChat = () => {
    clearChatSessionOnEnd({ sessionStorage, localStorage })

    // ページをリロードして新しいセッションを開始
    window.location.reload()
  }

  const handleCancelEndChat = () => {
    setShowEndChatModal(false)
  }

  const handleViewResults = () => {
    setShowCompletionModal(false)
    const context =
      userId && sessionId
        ? { userId: String(userId), sessionId }
        : getResultsSessionContext()
    if (context) {
      router.push(buildResultsPath(context))
      return
    }
    router.push('/')
  }

  const handleContinueChat = () => {
    setShowCompletionModal(false)
    setAnalysisComplete(false)
    // 入力フィールドを有効化するためにフォーカス
    setTimeout(() => {
      inputRef.current?.focus()
    }, 100)
  }

  const lastAssistantMessage = findLastAssistantQuestionMessage(messages)
  const choiceOptions: ChoiceOption[] = lastAssistantMessage
    ? extractChoices(lastAssistantMessage.content)
    : []
  const showChoiceButtons = choiceOptions.length >= 2 && !analysisComplete
  const inputPlaceholder = otherChoiceActive
    ? 'その他の内容を入力...'
    : showChoiceButtons
      ? selectedChoiceValue
        ? '任意: そう思う理由を一言（空でも送信可）'
        : '選択肢を選ぶか、同じ内容を入力してください'
      : 'メッセージを入力...'

  const canSend = otherChoiceActive
    ? input.trim().length > 0
    : selectedChoiceValue !== null || input.trim().length > 0

  useEffect(() => {
    if (!showChoiceButtons) {
      setOtherChoiceActive(false)
      setSelectedChoiceValue(null)
    }
  }, [showChoiceButtons])

  // 新しい質問が来たら選択をクリア
  useEffect(() => {
    setSelectedChoiceValue(null)
    setOtherChoiceActive(false)
  }, [lastAssistantMessage?.id])

  const handleOtherChoice = () => {
    setOtherChoiceActive(true)
    setSelectedChoiceValue(null)
    setInput('')
    setTimeout(() => inputRef.current?.focus(), 0)
  }

  const handleSelectChoice = (value: string) => {
    setOtherChoiceActive(false)
    setSelectedChoiceValue(value)
    setTimeout(() => inputRef.current?.focus(), 0)
  }

  return {
    mounted,
    messages,
    input,
    setInput,
    isLoading,
    analysisComplete,
    allPhasesCompleted,
    questionCount,
    totalQuestions,
    showCompletionModal,
    setShowCompletionModal,
    showEndChatModal,
    showTerminationModal,
    otherChoiceActive,
    selectedChoiceValue,
    historyLoadError,
    historyRetrying,
    historyLoading,
    messagesEndRef,
    messagesAreaRef,
    inputRef,
    progressTotals,
    suggestProvisional,
    choiceOptions,
    showChoiceButtons,
    inputPlaceholder,
    canSend,
    handleSend,
    handleReset,
    handleEndChat,
    handleConfirmEndChat,
    handleCancelEndChat,
    handleViewResults,
    handleContinueChat,
    handleRetryHistoryLoad,
    handleOtherChoice,
    handleSelectChoice,
  }
}
