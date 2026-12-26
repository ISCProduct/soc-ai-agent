'use client'

import { useCallback, useEffect, useRef, useState, Suspense } from 'react'
import dynamic from 'next/dynamic'
import { useRouter, useSearchParams } from 'next/navigation'
import { interviewLimits } from '@/lib/interview'
import { preloadLive2D } from '@/lib/interview/live2d-loader'
import { authService, User } from '@/lib/auth'
import ConsentDialog from './components/ConsentDialog'
import SelectionScreen, { type CompanyHints } from './components/SelectionScreen'
import LobbyScreen from './components/LobbyScreen'
import ReportScreen from './components/ReportScreen'
import { PageLoading } from '@/components/common/PageLoading'
import { GUEST_REGISTER_PATH } from '@/lib/guest-limits'
import { POSITIONS } from './constants'
import type { InterviewCompany, Position, InterviewStatus } from './types'
import { resolveCompanyByName } from './utils'
import { useInterviewCompanySearch } from './hooks/useInterviewCompanySearch'
import {
  clearInterviewLobbyDraft,
  loadInterviewLobbyDraft,
  resolvePositionFromDraft,
  saveInterviewLobbyDraft,
} from './lobbyDraft'
import { useInterviewMedia } from './hooks/useInterviewMedia'
import { useInterviewSession } from './hooks/useInterviewSession'
import { useCompanyStageContext } from './hooks/useCompanyStageContext'
import type { InterviewStage } from './interviewStage'
import { useResumeReference } from './hooks/useResumeReference'

/** three.js 依存の SessionScreen は選択/ロビーでは不要のため遅延ロード */
const SessionScreen = dynamic(() => import('./components/SessionScreen'), {
  ssr: false,
  loading: () => <PageLoading message="面接セッションを準備しています..." />,
})

function InterviewContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)
  // status は media（connected 時の video アタッチ）と session の両方から参照するため page で保持
  const [status, setStatus] = useState<InterviewStatus>('selection')
  const [interviewCompany, setInterviewCompany] = useState<InterviewCompany | null>(null)
  const [selectedPosition, setSelectedPosition] = useState<Position>(POSITIONS[0])
  // 面接の段階（SOCAIAGENT-853）。'' は指定なし（従来どおりの質問）
  const [interviewStage, setInterviewStage] = useState<InterviewStage | ''>('')

  const {
    allCompanies,
    setAllCompanies,
    companiesLoading,
    companiesLoadError,
    retryCompaniesLoad,
    loadCompanies,
    companySourceTab,
    setCompanySourceTab,
    companySearch,
    setCompanySearch,
    webSearchResults,
    setWebSearchResults,
    webSearchLoading,
    webSearchError,
    retryWebSearch,
  } = useInterviewCompanySearch(loading)
  const [positionCategory, setPositionCategory] = useState<'general' | 'sier'>('general')
  const [companyHints, setCompanyHints] = useState<CompanyHints | null>(null)
  const [hintsLoading, setHintsLoading] = useState(false)
  // companyHints がどの企業名のものか（企業を切り替えた直後に、前の企業の結果で判断しないため）
  const [hintsCompanyName, setHintsCompanyName] = useState<string | null>(null)
  const [hintsError, setHintsError] = useState<{ message: string; retryable: boolean } | null>(null)
  const [hintsRefreshKey, setHintsRefreshKey] = useState(0)

  const media = useInterviewMedia({ loading, status })
  const companyStage = useCompanyStageContext(interviewCompany?.id ?? 0, interviewCompany?.name ?? '')
  const resume = useResumeReference(status === 'lobby')
  const session = useInterviewSession({
    user,
    interviewCompany,
    companyQuestionHints: companyHints?.top_questions ?? [],
    selectedPosition,
    interviewStage,
    resumeReference: resume.resumeReference,
    media,
    status,
    setStatus,
  })

  // 企業を選んでいる間に面接官（Live2D）の資産を読み始める。面接開始時の表示待ちを短くするため
  useEffect(() => {
    // 面接官は面接ごとに男女交互なので両方読む
    preloadLive2D('male')
    preloadLive2D('female')
  }, [])

  // Auth check
  useEffect(() => {
    const storedUser = authService.getStoredUser()
    if (!storedUser) { router.replace('/login'); return }
    setUser(storedUser)
    setLoading(false)
  }, [router])

  // マッチング結果から遷移した場合: URL パラメータで企業を事前選択してロビーへ
  useEffect(() => {
    const companyNameParam = searchParams.get('company_name')
    const industry = searchParams.get('industry')
    const companyId = searchParams.get('company_id')
    if (!companyNameParam || loading) return
    const parsedId = companyId ? parseInt(companyId, 10) : 0
    setInterviewCompany({
      id: Number.isFinite(parsedId) ? parsedId : 0,
      name: companyNameParam,
      industry: industry || undefined,
    })
    setStatus('lobby')
    if (!companyId || parsedId === 0) {
      void resolveCompanyByName(companyNameParam, { industry: industry || undefined }).then((resolved) => {
        setInterviewCompany((prev) =>
          prev?.name === companyNameParam ? resolved : prev,
        )
      })
    }
  }, [loading, searchParams])

  // 面接の段階の初期選択（SOCAIAGENT-853）。
  // 予定に次の面接があれば、その企業の予定を取り終えた時点で1回だけ、その段階を選んでおく。
  // 学生が手で選んだあとは適用しない（遅れて届いた予定で上書きしない）。選択画面のときだけ動かす。
  // ロビーにいる間に予定が届いたら、選択画面へ戻ったときに適用する（status を依存に入れる）。
  // 下書きから復元した段階は、適用済みとして記録して上書きしない。
  const stageTouchedRef = useRef(false)
  const stageAppliedForRef = useRef<string | null>(null)
  const chooseInterviewStage = useCallback((stage: InterviewStage | '') => {
    stageTouchedRef.current = true
    setInterviewStage(stage)
  }, [])

  // 企業（id か名前）が変わったら、段階を指定なしに戻し、前の企業の募集職種も選んだままにしない（今の分類の先頭に戻す）。
  // ただし同じ企業名のまま id だけ 0 と登録 ID のあいだで変わったとき（仮選択の解決や入力し直し。どちらの向きも）は
  // 同じ企業なので、選んだ段階を残す。
  // この effect は下の初期選択より先に置く（同じ描画で両方動くとき、戻してから選ぶ）
  const prevCompanyRef = useRef<{ id: number; name: string } | null>(null)
  useEffect(() => {
    const prev = prevCompanyRef.current
    const id = interviewCompany?.id ?? 0
    const name = interviewCompany?.name ?? ''
    prevCompanyRef.current = interviewCompany ? { id, name } : null
    if (status !== 'selection') return
    // 企業固有の職種の分類は選んだときの分類なので、その分類の先頭に戻す
    setSelectedPosition((p) => (p.id.startsWith('job-') ? POSITIONS.find((x) => x.category === p.category) ?? POSITIONS[0] : p))
    if (prev && prev.name === name && (prev.id === 0 || id === 0)) return
    stageTouchedRef.current = false
    stageAppliedForRef.current = null
    setInterviewStage('')
    // status は依存に入れない（ロビーから戻っただけで、学生が選び直した段階を戻さないため）
  }, [interviewCompany?.id, interviewCompany?.name])

  const scheduledStage = companyStage.scheduled
  useEffect(() => {
    if (status !== 'selection' || !scheduledStage || stageTouchedRef.current) return
    const name = (interviewCompany?.name ?? '').trim()
    // 別の企業名に対する結果や、すでに適用した企業には使わない
    if (!name || scheduledStage.companyName !== name || stageAppliedForRef.current === name) return
    stageAppliedForRef.current = name
    setInterviewStage(scheduledStage.stage)
  }, [status, scheduledStage])

  // リロード時: sessionStorage の下書きからロビー（企業・職種）を復元する
  useEffect(() => {
    if (loading) return
    if (searchParams.get('company_name')) return
    const draft = loadInterviewLobbyDraft()
    if (!draft) return
    setInterviewCompany(draft.company)
    setSelectedPosition(resolvePositionFromDraft(draft.positionId, draft.positionCategory, draft.positionTitle))
    setPositionCategory(draft.positionCategory)
    setInterviewStage(draft.stage ?? '')
    stageAppliedForRef.current = draft.company.name.trim()
    setStatus('lobby')
  }, [loading, searchParams])

  // ロビー以降は下書きを保持（リロードで会社選択へ戻らないようにする）
  useEffect(() => {
    if (status !== 'lobby' && status !== 'connecting' && status !== 'connected') return
    if (!interviewCompany?.name) return
    saveInterviewLobbyDraft({
      company: interviewCompany,
      positionId: selectedPosition.id,
      positionCategory,
      positionTitle: selectedPosition.title,
      stage: interviewStage,
    })
  }, [status, interviewCompany, selectedPosition.id, selectedPosition.title, positionCategory, interviewStage])

  // 面接完了後は下書きを破棄（次回は選択画面から）
  useEffect(() => {
    if (status === 'finished') clearInterviewLobbyDraft()
  }, [status])


  // 面接傾向が出ないまま面接へ進んだ企業は、管理者が企業情報を取りに行けるよう知らせる。
  // 企業名の入力中は知らせない（入力途中の名前を載せないため）。ロビー以降に入った時点、または
  // ロビーで読み込みが終わった時点で、企業ごとに1回だけ送る。マッチング結果や下書きから直接
  // ロビーへ入った場合も同じ。失敗しても面接は止めない。
  const reportedHintGapRef = useRef<string | null>(null)
  useEffect(() => {
    const name = interviewCompany?.name
    if (!name || status === 'selection' || hintsLoading || hintsError || companyHints === null || hintsCompanyName !== name) return
    if (companyHints.style_tags.length > 0 || companyHints.top_questions.length > 0 || companyHints.company_brief) return
    if (reportedHintGapRef.current === name) return
    reportedHintGapRef.current = name
    void fetch('/api/companies/interview-hints/missing', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
      body: JSON.stringify({ company_name: name, position: selectedPosition.title }),
    }).catch(() => { /* 知らせられなくても面接は続ける */ })
  }, [status, interviewCompany?.name, companyHints, hintsCompanyName, hintsLoading, hintsError, selectedPosition.title])

  // 企業別面接傾向ヒント取得。
  // 選択画面で企業名を入力している間（仮選択）は読みに行かない。登録企業に解決した・Web 検索の結果を選んだ・
  // ロビーへ進んだときに読む。企業を変えたら前の呼び出しは中断する（SOCAIAGENT-1030）
  const hintsWaitingForCompany = interviewCompany?.provisional === true && status === 'selection'
  useEffect(() => {
    setCompanyHints(null)
    setHintsError(null)
    if (!interviewCompany?.name || hintsWaitingForCompany) {
      setHintsLoading(false)
      return
    }
    setHintsLoading(true)
    const controller = new AbortController()
    const cancelled = () => controller.signal.aborted
    const retryableError = { message: '通信状況を確認して再読み込みしてください。', retryable: true }
    const timer = setTimeout(() => {
      void fetch('/api/companies/interview-hints', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ company_name: interviewCompany.name, position: selectedPosition.title }),
        signal: controller.signal,
      })
        .then(async (response) => {
          if (!response.ok) {
            const errorBody: unknown = await response.json().catch(() => null)
            if (cancelled()) return
            if (
              response.status === 429
              && typeof errorBody === 'object'
              && errorBody !== null
              && 'code' in errorBody
              && errorBody.code === 'ai_budget_exceeded'
              && 'error' in errorBody
              && typeof errorBody.error === 'string'
            ) {
              setHintsError({ message: errorBody.error, retryable: false })
            } else {
              setHintsError(retryableError)
            }
            return
          }
          const data: unknown = await response.json()
          if (cancelled()) return
          if (
            typeof data !== 'object'
            || data === null
            || !('style_tags' in data)
            || !Array.isArray(data.style_tags)
            || !data.style_tags.every((tag) => typeof tag === 'string')
            || !('top_questions' in data)
            || !Array.isArray(data.top_questions)
            || !data.top_questions.every((question) => typeof question === 'string')
            || ('company_brief' in data && typeof data.company_brief !== 'string')
          ) {
            setHintsError({ message: '企業の面接傾向を正しく読み取れませんでした。', retryable: true })
            return
          }
          setCompanyHints(data as CompanyHints)
          setHintsCompanyName(interviewCompany.name)
        })
        // 中断（AbortError）は企業を切り替えただけなのでエラーを出さない
        .catch(() => {
          if (!cancelled()) setHintsError(retryableError)
        })
        .finally(() => { if (!cancelled()) setHintsLoading(false) })
    }, 600)
    return () => { controller.abort(); clearTimeout(timer) }
  }, [interviewCompany?.name, selectedPosition.title, hintsRefreshKey, hintsWaitingForCompany])

  const retryHints = useCallback(() => {
    setHintsRefreshKey((key) => key + 1)
  }, [])


  const handleBackToSelection = useCallback(() => {
    clearInterviewLobbyDraft()
    media.stopStream()
    setStatus('selection')
    router.replace('/interview')
  }, [router, setStatus, media])

  if (loading || !user) {
    return <PageLoading message="面接画面を準備しています..." />
  }

  const isActive = status === 'connecting' || status === 'connected'
  const isConnected = status === 'connected'
  const questionDurationSeconds = Math.max(60, interviewLimits.questionDurationSeconds || 180)
  const totalQuestionCount = session.totalQuestionCount
  const questionProgress = Math.min(100, Math.round((session.questionElapsedSeconds / questionDurationSeconds) * 100))
  const questionRemainingSeconds = Math.max(0, questionDurationSeconds - session.questionElapsedSeconds)
  const questionRemainingLabel = (() => {
    if (questionRemainingSeconds <= 0) return '次の質問へ移行中...'
    if (questionRemainingSeconds < 60) return `あと${questionRemainingSeconds}秒で次の質問へ`
    const m = Math.floor(questionRemainingSeconds / 60)
    const s = questionRemainingSeconds % 60
    return s > 0 ? `あと${m}分${s}秒で次の質問へ` : `あと${m}分で次の質問へ`
  })()
  const companyName = interviewCompany?.name || 'AI面接練習'
  const partialAi = session.partialAi

  // ─────────────────────────────────────────────
  // SELECTION SCREEN  (Step 1 of 3)
  // ─────────────────────────────────────────────
  if (status === 'selection') {
    return (
      <SelectionScreen
        user={user}
        interviewCompany={interviewCompany}
        setInterviewCompany={setInterviewCompany}
        companySourceTab={companySourceTab}
        setCompanySourceTab={setCompanySourceTab}
        companySearch={companySearch}
        setCompanySearch={setCompanySearch}
        allCompanies={allCompanies}
        setAllCompanies={setAllCompanies}
        companiesLoading={companiesLoading}
        companiesLoadError={companiesLoadError}
        onRetryCompaniesLoad={retryCompaniesLoad}
        loadCompanies={loadCompanies}
        webSearchResults={webSearchResults}
        setWebSearchResults={setWebSearchResults}
        webSearchLoading={webSearchLoading}
        webSearchError={webSearchError}
        onRetryWebSearch={retryWebSearch}
        positionCategory={positionCategory}
        setPositionCategory={setPositionCategory}
        selectedPosition={selectedPosition}
        setSelectedPosition={setSelectedPosition}
        companyHints={companyHints}
        hintsLoading={hintsLoading}
        hintsError={hintsError?.message}
        onRetryHints={hintsError?.retryable ? retryHints : undefined}
        questionDurationSeconds={questionDurationSeconds}
        companyPositions={companyStage.positions}
        companyPositionsError={companyStage.positionsError}
        onRetryCompanyPositions={companyStage.retryPositions}
        scheduleError={companyStage.scheduleError}
        onRetrySchedule={companyStage.retrySchedule}
        interviewStage={interviewStage}
        setInterviewStage={chooseInterviewStage}
        onStartInterview={() => {
          if (interviewCompany?.name) {
            saveInterviewLobbyDraft({
              company: interviewCompany,
              positionId: selectedPosition.id,
              positionCategory,
              positionTitle: selectedPosition.title,
              stage: interviewStage,
            })
          }
          setStatus('lobby')
        }}
      />
    )
  }

  // ─────────────────────────────────────────────
  // 録画同意ダイアログ（LOBBY / SESSION 画面で共有）
  // ─────────────────────────────────────────────
  const consentDialog = (
    <ConsentDialog
      open={session.consentDialogOpen}
      consentGiven={session.consentGiven}
      onConsentChange={session.setConsentGiven}
      onClose={() => session.setConsentDialogOpen(false)}
      onConfirm={() => { session.setConsentDialogOpen(false); session.handleJoin() }}
    />
  )

  // ─────────────────────────────────────────────
  // LOBBY SCREEN
  // ─────────────────────────────────────────────
  if (status === 'lobby') {
    return (
      <LobbyScreen
        userName={user.name}
        companyName={companyName}
        positionTitle={selectedPosition.title}
        interviewCompany={interviewCompany}
        fromMatchingResults={Boolean(searchParams.get('company_name'))}
        lobbyPermissionError={media.lobbyPermissionError}
        onRetryPermissions={() => { void media.retryLobbyPreview() }}
        micEnabled={media.micEnabled}
        cameraEnabled={media.cameraEnabled}
        onToggleMic={media.toggleMic}
        onToggleCamera={media.toggleCamera}
        lobbyVideoRef={media.lobbyVideoRef}
        lobbyStream={media.lobbyStream}
        micId={media.micId}
        cameraId={media.cameraId}
        speakerId={media.speakerId}
        onSelectMic={(id) => { void media.selectInputDevice('mic', id) }}
        onSelectCamera={(id) => { void media.selectInputDevice('camera', id) }}
        onSelectSpeaker={media.selectSpeaker}
        onBack={handleBackToSelection}
        consentGiven={session.consentGiven}
        onConsentChange={session.setConsentGiven}
        resumeReferenceVisible={resume.visible}
        resumeReference={resume.enabled}
        onResumeReferenceChange={resume.setEnabled}
        onJoin={session.handleJoin}
      />
    )
  }

  // ─────────────────────────────────────────────
  // REPORT SCREEN (finished)
  // ─────────────────────────────────────────────
  if (status === 'finished') {
    return (
      <ReportScreen
        onPracticeAgain={handleBackToSelection}
        reportStartedAt={session.reportStartedAt}
        questionCount={session.currentQuestionIndex}
        durationSeconds={session.elapsedSeconds}
        companyName={interviewCompany?.name}
        positionTitle={selectedPosition.title}
        errorMessage={session.errorMessage}
        reportStatus={session.reportStatus}
        report={session.report}
        scoresBefore={session.scoresBefore}
        scoresAfter={session.scoresAfter}
        session={session.session}
        userId={user?.user_id}
        emailSending={session.emailSending}
        emailSent={session.emailSent}
        emailError={session.emailError}
        isGuest={!user || user.is_guest}
        onRegisterClick={() => router.push(GUEST_REGISTER_PATH)}
        onSendEmail={session.sendReportEmail}
        onRetryReport={() => { void session.retryReportPolling() }}
        reportRetryError={session.reportRetryError}
        reportProgress={session.reportProgress}
        reportFailedByServer={session.reportFailedByServer}
        finishFailed={session.finishFailed}
        onRetryFinish={session.retryFinish}
        finishRetrying={session.finishRetrying}
        utteranceSaveFailed={session.utteranceSaveFailed}
        videoUploadStatus={session.videoUploadStatus}
        videoUploadProgress={session.videoUploadProgress}
        videoSizeWarning={session.videoSizeWarning}
      />
    )
  }

  // ─────────────────────────────────────────────
  // SESSION SCREEN (connecting / connected / error)
  // ─────────────────────────────────────────────
  return (
    <SessionScreen
      status={status}
      companyName={companyName}
      userName={user.name}
      isActive={isActive}
      isConnected={isConnected}
      remainingSeconds={session.remainingSeconds}
      sessionWarningShown={session.sessionWarningShown}
      currentQuestionIndex={session.currentQuestionIndex}
      totalQuestionCount={totalQuestionCount}
      questionProgress={questionProgress}
      questionRemainingSeconds={questionRemainingSeconds}
      questionRemainingLabel={questionRemainingLabel}
      isDeepeningQuestion={session.isDeepeningQuestion}
      questionCategory={session.questionCategory}
      avatarGender={session.avatarGender}
      aiLevel={session.aiLevel}
      aiSpeaking={session.aiSpeaking}
      studentPauseCount={session.studentPauseCount}
      cameraEnabled={media.cameraEnabled}
      captionsVisible={session.captionsVisible}
      handsFreeMode={session.handsFreeMode}
      canBargeIn={!session.realtimeMode && session.questionPlaying && session.bargeInEnabled && session.bargeInStatus === 'ready' && media.micEnabled}
      bargeIn={session.realtimeMode ? undefined : {
        enabled: session.bargeInEnabled,
        status: session.bargeInStatus,
        onToggle: () => session.setBargeInEnabled(p => !p),
      }}
      utterances={session.utterances}
      partialAi={partialAi}
      partialUser={session.partialUser}
      isRecording={session.isRecording}
      turnPending={session.turnPending}
      errorMessage={session.errorMessage}
      turnFailed={session.turnFailed}
      questionCutOff={session.questionCutOff}
      onRetryQuestion={session.retryRealtimeQuestion}
      utteranceSaveFailed={session.utteranceSaveFailed}
      voiceDegradeText={session.voiceDegradeText}
      textContinueMode={session.textContinueMode}
      sessionVideoCallbackRef={media.sessionVideoCallbackRef}
      transcriptEndRef={session.transcriptEndRef}
      consentDialog={consentDialog}
      onToggleCamera={media.toggleCamera}
      onToggleCaptions={() => session.setCaptionsVisible(p => !p)}
      onToggleHandsFree={() => session.setHandsFreeMode(p => !p)}
      onStartRecording={session.startRecording}
      onStopRecording={session.stopRecording}
      onSubmitTextAnswer={(text) => { void session.sendTurnText(text) }}
      onJoin={() => { void session.handleReconnect() }}
      onStop={session.handleStop}
    />
  )
}

export default function PageContent() {
  return (
    <Suspense fallback={<PageLoading message="面接画面を準備しています..." />}>
      <InterviewContent />
    </Suspense>
  )
}
