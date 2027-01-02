'use client'

import { useEffect, useRef, useState } from 'react'
import * as Sentry from '@sentry/nextjs'
import { User } from '@/lib/auth'
import { interviewApi, interviewLimits, InterviewSession, type VideoUploadError } from '@/lib/interview'
import { parseMediaError } from '@/lib/interview/utils'
import { WeightScore } from '@/components/feedback/ScoreUpdateBanner'
import type { InterviewMedia } from './useInterviewMedia'
import { useHandsFreeVad } from './useHandsFreeVad'
import { useInterviewAudioPlayback } from './useInterviewAudioPlayback'
import { useInterviewRecorder } from './useInterviewRecorder'
import { useInterviewClock } from './useInterviewClock'
import { useInterviewReport, SCORE_COMPARISON_URL } from './useInterviewReport'
import { useInterviewTurns } from './useInterviewTurns'
import { createInterviewRealtime, type InterviewRealtime } from './useInterviewRealtime'
import { NO_ANSWER_REPORT_MESSAGE, resolveFinishOutcomeMessage } from '../finishOutcome'
import {
  nextSttFailStreak,
  shouldEnterTextContinue,
  voiceDegradeBannerText,
  type VoiceDegradeReason,
} from '../lib/aiFallback'
import { getNextAvatarGender } from '../utils'
import type { Utterance, InterviewCompany, Position, InterviewStatus } from '../types'
import type { InterviewStage } from '../interviewStage'

export { REPORT_RETRY_FAILED_MESSAGE, type ReportStatus } from './useInterviewReport'

type UseInterviewSessionArgs = {
  user: User | null
  interviewCompany: InterviewCompany | null
  companyQuestionHints: string[]
  selectedPosition: Position
  /** 面接の段階（SOCAIAGENT-853）。未選択は従来どおりの質問 */
  interviewStage?: InterviewStage | ''
  /** 履歴書の参照（#2274）。ロビーで表示を見て有効のまま始めたときだけ true */
  resumeReference?: boolean
  media: InterviewMedia
  status: InterviewStatus
  setStatus: (status: InterviewStatus) => void
}

/**
 * 面接セッションのライフサイクル（参加・ターン・終了・レポート・録音）。
 * メディア refs は media 側が所有し、ここでは利用のみ。
 */
export function useInterviewSession({
  user,
  interviewCompany,
  companyQuestionHints,
  selectedPosition,
  interviewStage = '',
  resumeReference = false,
  media,
  status,
  setStatus,
}: UseInterviewSessionArgs) {
  const [errorMessage, setErrorMessage] = useState<string | null>(null)
  const [turnFailed, setTurnFailed] = useState(false)
  const [utterances, setUtterances] = useState<Utterance[]>([])
  const [partialUser, setPartialUser] = useState('')
  const [partialAi, setPartialAi] = useState('')
  const [session, setSession] = useState<InterviewSession | null>(null)
  /** 学生の発話に区切りが来るたびに増える。面接官アバターの相槌の合図（#1646）。 */
  const [studentPauseCount, setStudentPauseCount] = useState(0)
  // 面接官は面接ごとに男女交互。声(バックエンドの interviewer_gender)と見た目(Live2D)を同じ値で揃える。
  const [avatarGender, setAvatarGender] = useState<'male' | 'female'>('male')
  const [captionsVisible, setCaptionsVisible] = useState(true)
  const [handsFreeMode, setHandsFreeMode] = useState(false)
  const [bargeInEnabled, setBargeInEnabled] = useState(true)
  const [realtimeMode, setRealtimeMode] = useState(false)
  const [questionCutOff, setQuestionCutOff] = useState(false)
  const [consentDialogOpen, setConsentDialogOpen] = useState(false)
  const [consentGiven, setConsentGiven] = useState(false)
  const [videoUploadStatus, setVideoUploadStatus] = useState<'idle' | 'uploading' | 'done' | 'error'>('idle')
  const [videoUploadProgress, setVideoUploadProgress] = useState(0)
  const [videoSizeWarning, setVideoSizeWarning] = useState<string | null>(null)
  const [scoresBefore, setScoresBefore] = useState<WeightScore[] | null>(null)
  /** 面接終了API(finishSession)が失敗したかどうか。true の間はレポート画面に再試行UIを出す(#1015) */
  const [finishFailed, setFinishFailed] = useState(false)
  /** 終了の再試行(retryFinish)の実行中か。二重押下を防ぐ（SOCAIAGENT-1064） */
  const [finishRetrying, setFinishRetrying] = useState(false)
  const finishRetryingRef = useRef(false)
  /**
   * 発話を書き起こしへ保存できなかったか。true の間は面接画面・レポート画面に警告を出す(#1476)。
   * 発話はサーバーが /start-turn・/turn の中で保存し、失敗を応答の utterance_save_failed で返す(#1969)。
   */
  const [utteranceSaveFailed, setUtteranceSaveFailed] = useState(false)
  /**
   * 音声縮退・テキスト継続（#1831）。
   * バナー理由は直近ターンの結果（復旧したら null）。文字回答欄だけ sticky。
   */
  const [voiceDegradeReason, setVoiceDegradeReason] = useState<VoiceDegradeReason>(null)
  const [textContinueMode, setTextContinueMode] = useState(false)
  const textContinueModeRef = useRef(false)
  textContinueModeRef.current = textContinueMode
  /** stt_failed の連続回数。無音1回でハンズフリーを止めない（#1831 再レビュー）。 */
  const sttFailStreakRef = useRef(0)
  const transcriptEndRef = useRef<HTMLDivElement | null>(null)
  // タイマーのsetIntervalコールバックがstale closureでhandleStop実行時点の
  // session/userを読んでしまう(#926)のを防ぐため、常に最新値を反映するrefを使う
  const sessionRef = useRef<InterviewSession | null>(null)
  const userRef = useRef<User | null>(null)
  /**
   * 終了処理の実行中・実行済みか(#2573)。時間切れの判定はタイマーで毎秒成り立ち、タイマーを止める
   * cleanupConnection は録画の取得を待った後なので、その間に handleStop が重ねて呼ばれる。
   * 「完了する」と時間切れが重なった場合も含め、1回の面接で終了処理を1回だけにする。次の参加で戻す。
   */
  const stoppingRef = useRef(false)
  /**
   * 参加処理の世代（SOCAIAGENT-1060）。参加・終了・アンマウントで進める。
   * 「接続中...」の間に終了すると、裏で続く参加処理が後から面接画面へ戻してしまうため、
   * handleJoin は各 await の後でこの値が変わっていないかを見て、変わっていたら中止する。
   */
  const joinGenerationRef = useRef(0)
  // 実験フラグがオンの面接だけ会話 Realtime を使う。オフなら null のまま Turn を使う。
  const realtimeRef = useRef<InterviewRealtime | null>(null)
  const realtimeAudioRef = useRef<HTMLAudioElement | null>(null)

  // 小さなフックへ渡す後段の関数（sendTurn / handleStop）は、このレンダーで後から定義するものを
  // 呼び出し時に参照する。分割前と同じく「録音・タイマーを始めたレンダー」の関数が呼ばれる。
  const {
    aiLevel, aiSpeaking, setAiSpeaking, aiSpeakingRef, questionPlaying, playingQuestionRef,
    aiAudioCtxRef, audioGenerationRef, playAudioBlob, stopAudioPlayback,
  } = useInterviewAudioPlayback()
  const {
    isRecording, setIsRecording, isRecordingRef, turnPending, setTurnPending, turnPendingRef,
    mediaRecorderRef, recorderFormatRef, discardTurnRef, audioChunksRef,
    startRecordingRef, stopRecordingRef, discardRecordingRef, startRecording, stopRecording,
    startBargeInRecording, discardBargeInRecording,
  } = useInterviewRecorder({ media, sendTurn: () => sendTurn() })
  const {
    remainingSeconds, setRemainingSeconds, elapsedSeconds, setElapsedSeconds,
    currentQuestionIndex, setCurrentQuestionIndex, totalQuestionCount, setTotalQuestionCount,
    questionElapsedSeconds, setQuestionElapsedSeconds, isDeepeningQuestion, setIsDeepeningQuestion,
    questionCategory, setQuestionCategory, sessionWarningShown, setSessionWarningShown,
    timerRef, questionStartedAtRef, startTimer,
  } = useInterviewClock({ selectedPosition, handleStop: (forced?: boolean) => handleStop(forced) })
  const {
    report, setReport, reportStatus, setReportStatus, reportProgress, setReportProgress,
    reportFailedByServer, setReportFailedByServer, reportStartedAt, reportRetryError, setReportRetryError,
    emailSending, emailSent, emailError, scoresAfter, stopReportPolling,
    startReportPolling, retryReportPolling, sendReportEmail, resetReportState,
  } = useInterviewReport({
    session,
    user,
    onNotFinished: () => {
      setFinishFailed(true)
      setErrorMessage(resolveFinishOutcomeMessage({ finishFailed: true, forced: false }))
    },
  })
  const {
    inFlightTurnRef, startTurnSettledRef, historyRef, companyContextRef, companyContextGenerationRef,
    doStartTurn, sendTurn, sendTurnText,
  } = useInterviewTurns({
    user,
    session,
    interviewCompany,
    companyQuestionHints,
    selectedPosition,
    interviewStage,
    resumeReference,
    remainingSeconds,
    currentQuestionIndex,
    totalQuestionCount,
    questionElapsedSeconds,
    setCurrentQuestionIndex,
    setTotalQuestionCount,
    setQuestionElapsedSeconds,
    setIsDeepeningQuestion,
    setQuestionCategory,
    questionStartedAtRef,
    audioChunksRef,
    recorderFormatRef,
    setTurnPending,
    audioGenerationRef,
    playAudioBlob,
    setUtterances,
    setErrorMessage,
    setUtteranceSaveFailed,
    setTurnFailed,
    onLimitReached: () => { void handleStop(false, true) },
    onVoiceDegradeUpdate: (reason) => {
      setVoiceDegradeReason(reason)
      sttFailStreakRef.current = nextSttFailStreak(reason, sttFailStreakRef.current)
      // 入ったあとのターンで、学生が戻したトグルをまた OFF にしない（#1831 再レビュー）
      if (!textContinueModeRef.current && shouldEnterTextContinue(reason, sttFailStreakRef.current)) {
        setTextContinueMode(true)
        setCaptionsVisible(true)
        // VAD を止めるならトグル表示も OFF に揃える（#1831 再レビュー）
        setHandsFreeMode(false)
        setBargeInEnabled(false)
      }
    },
  })

  const bargeInStatus = useHandsFreeVad({
    // 文字回答に入るときはトグルを OFF にする。その後学生が ON に戻したら、その操作を尊重する。
    enabled: handsFreeMode,
    bargeInEnabled,
    bargeInSupported: !realtimeMode,
    status,
    audioContextRef: aiAudioCtxRef,
    streamRef: media.streamRef,
    isRecording,
    turnPending,
    isRecordingRef,
    turnPendingRef,
    aiSpeakingRef,
    playingQuestionRef,
    stoppingRef,
    micEnabled: media.micEnabled,
    startRecording: () => {
      if (realtimeRef.current) realtimeRef.current.beginAnswer()
      else startRecordingRef.current()
    },
    startBargeInRecording: (recording) => {
      if (realtimeRef.current || !startBargeInRecording(recording)) return false
      stopAudioPlayback()
      return true
    },
    discardBargeInRecording,
    stopRecording: () => {
      if (realtimeRef.current) void realtimeRef.current.endAnswer()
      else stopRecordingRef.current()
    },
    discardRecording: () => {
      if (realtimeRef.current) realtimeRef.current.close()
      else discardRecordingRef.current()
    },
    onPause: () => setStudentPauseCount((n) => n + 1),
  })

  useEffect(() => { userRef.current = user }, [user])

  // Cleanup on unmount
  // 参加処理の応答待ち中に離れても、作成済みのセッションが in_progress のまま残らないよう keepalive で終了する
  // （終了処理中は handleStop に任せる。pagehide と同様、冪等な終了APIなので二重送信は無害。SOCAIAGENT-1060）
  useEffect(() => () => {
    joinGenerationRef.current++
    const currentSession = sessionRef.current
    const currentUser = userRef.current
    if (currentSession && currentUser && !stoppingRef.current) {
      interviewApi.finishSessionKeepalive(currentSession.id, currentUser.user_id)
    }
    cleanupConnection(true)
  }, [])

  // ページを離れる（リロード・タブを閉じる・戻る）と面接が in_progress のまま残り、同時面接の枠を塞ぐ。
  // 面接中だけ、離れる瞬間に終了APIを keepalive で送る（SOCAIAGENT-1061）。終了処理中なら handleStop に任せる。
  useEffect(() => {
    if (status !== 'connected') return
    let sentSessionId: number | null = null
    const onPageHide = (event: PageTransitionEvent) => {
      // bfcache に入るだけ（persisted=true）なら戻ったとき面接が続くので終了しない。取りこぼしは定期処理が閉じる
      if (event.persisted) return
      const currentSession = sessionRef.current
      const currentUser = userRef.current
      if (stoppingRef.current || !currentSession || !currentUser || sentSessionId === currentSession.id) return
      sentSessionId = currentSession.id
      interviewApi.finishSessionKeepalive(currentSession.id, currentUser.user_id)
    }
    window.addEventListener('pagehide', onPageHide)
    return () => window.removeEventListener('pagehide', onPageHide)
  }, [status])

  // Auto-scroll transcript
  useEffect(() => {
    transcriptEndRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [utterances, partialAi])

  const cleanupConnection = (invalidateCompanyContext = false) => {
    audioGenerationRef.current++
    if (invalidateCompanyContext) companyContextGenerationRef.current++
    if (timerRef.current) { clearInterval(timerRef.current); timerRef.current = null }
    stopReportPolling()
    questionStartedAtRef.current = null
    discardBargeInRecording()
    if (mediaRecorderRef.current) {
      // 録音中に終了した場合、stop() の onstop で新しいターンを送ると
      // 終了API(=レポート生成のキュー投入)より後に発話が積まれる(#1476)。
      // まだ確定していない録音なので送らずに捨てる（VADの空振りと同じ扱い）。
      //
      // state は見ない。MediaRecorder.stop() は state を即座に 'inactive' にする一方で
      // onstop は後のタスクで発火するため、「送信ボタンを押した直後に終了した」場合の
      // 未処理の録音が state では 'inactive' と区別できない。この録音を見逃すと、
      // onstop がまだ trackTurn を呼んでいない＝待つべき Promise も無いまま
      // finishSession の後に /turn が飛び、最後の回答がレポートから落ちる。
      discardTurnRef.current = true
      if (mediaRecorderRef.current.state !== 'inactive') mediaRecorderRef.current.stop()
      mediaRecorderRef.current = null
    }
    stopAudioPlayback()
    realtimeRef.current?.close()
    realtimeRef.current = null
    if (realtimeAudioRef.current) {
      realtimeAudioRef.current.pause()
      realtimeAudioRef.current.srcObject = null
      realtimeAudioRef.current = null
    }
    if (aiAudioCtxRef.current) { aiAudioCtxRef.current.close().catch(() => {}); aiAudioCtxRef.current = null }
    media.stopStream()
    setIsRecording(false); setTurnPending(false); setAiSpeaking(false)
  }

  const handleJoinWithConsent = () => {
    if (!consentGiven) {
      setConsentDialogOpen(true)
      return
    }
    handleJoin()
  }

  /**
   * 画面がもう持っていないセッションをサーバー上で終了させる。失敗は握り、短く2回まで再試行する
   * （FinishSession は冪等）。それでも失敗した in_progress は定期処理（CloseStaleSessions）が閉じる。
   * ready のまま残った行（開始前に中止して終了も失敗）は定期処理の対象外だが、枠は取っていないので残るだけ。SOCAIAGENT-1060
   */
  const finishAbandonedSession = async (sessionId: number, userId: number) => {
    for (let attempt = 0; attempt < 3; attempt++) {
      if (attempt > 0) await new Promise((resolve) => setTimeout(resolve, 500))
      try {
        await interviewApi.finishSession(sessionId, userId)
        return
      } catch { /* 再試行する */ }
    }
  }

  const handleJoin = async () => {
    if (!user) return
    const joinGeneration = ++joinGenerationRef.current
    const aborted = () => joinGeneration !== joinGenerationRef.current
    stoppingRef.current = false
    // 前回のセッションを、接続中の終了（handleStop）やレポートの再試行が拾わないようにする（SOCAIAGENT-1060）
    sessionRef.current = null
    setSession(null)
    companyContextGenerationRef.current++
    setErrorMessage(null)
    setTurnFailed(false)
    setQuestionCutOff(false)
    setUtterances([])
    setPartialUser(''); setPartialAi('')
    resetReportState()
    setScoresBefore(null)
    setVideoUploadStatus('idle'); setVideoUploadProgress(0); setVideoSizeWarning(null)
    setFinishFailed(false)
    finishRetryingRef.current = false
    setFinishRetrying(false)
    setVoiceDegradeReason(null)
    setTextContinueMode(false)
    sttFailStreakRef.current = 0
    setRemainingSeconds(interviewLimits.maxMinutes * 60)
    setElapsedSeconds(0)
    setCurrentQuestionIndex(1)
    setTotalQuestionCount(Math.max(1, selectedPosition.questions))
    setQuestionElapsedSeconds(0)
    setSessionWarningShown(false)
    setUtteranceSaveFailed(false)
    // 前回の面接でハングしたターンを次の終了処理が待ち続けないよう、参加時に捨てる
    inFlightTurnRef.current = Promise.resolve()
    startTurnSettledRef.current = Promise.resolve()
    historyRef.current = []
    companyContextRef.current = { reading: '', readingResolved: false }

    try {
      setStatus('connecting')
      // ユーザー操作中に AudioContext を事前作成・resume（autoplay policy 対策）
      try {
        if (!aiAudioCtxRef.current || aiAudioCtxRef.current.state === 'closed') {
          aiAudioCtxRef.current = new AudioContext()
        }
        await aiAudioCtxRef.current.resume()
      } catch { /* 非対応環境は無視 */ }
      if (aborted()) return

      const stream = await media.ensureStream()
      if (aborted()) return
      // 取得の後に戻す。前に戻すと、ここで新しく取ったストリームには効かない（SOCAIAGENT-1059）
      media.enableAllTracks(stream)

      const nextGender = getNextAvatarGender()
      setAvatarGender(nextGender)
      const created = await interviewApi.createSession(user.user_id, 'ja', nextGender)
      if (aborted()) {
        // 終了（handleStop）はこのセッションを知らないので、ここで閉じる
        void finishAbandonedSession(created.id, user.user_id)
        return
      }
      sessionRef.current = created
      setSession(created)
      // ここから先の中止では閉じない。終了処理（handleStop）がこのセッションを拾い、
      // 応答待ちのターンを待ってから終了APIを呼ぶ（先に閉じるとレポートが最後の回答抜きで作られる。#1476）
      await interviewApi.startSession(created.id, user.user_id)
      if (aborted()) return
      // session-info が落ちても、本番既定の Turn では面接を始められるようにする。
      let experiment = false
      try {
        experiment = (await interviewApi.getRealtimeSessionInfo()).realtime_experiment
      } catch {
        experiment = false
      }
      if (aborted()) return
      // 割り込みは Turn のみ。接続済み画面へ切り替える前に実験経路を確定する。
      setRealtimeMode(experiment && !!stream)
      setStatus('connected')

      if (stream) {
        media.startVideoRecording(stream)
      }

      startTimer()
      if (experiment && stream) {
        const realtime = createInterviewRealtime()
        realtimeRef.current = realtime
        await realtime.connect({
          sessionId: created.id,
          stream,
          interviewCompany,
          selectedPosition,
          interviewStage,
          resumeReference,
          companyQuestionHints,
          totalQuestionCount: Math.max(1, selectedPosition.questions),
          aiAudioRef: realtimeAudioRef,
          setAiSpeaking,
          setTurnPending,
          setIsRecording,
          setUtterances,
          setPartialAi,
          setPartialUser,
          setErrorMessage,
          setUtteranceSaveFailed,
          setQuestionCategory,
          setIsDeepeningQuestion,
          setTotalQuestionCount,
          setQuestionCutOff,
        })
      } else {
        await doStartTurn(created.id, user.user_id)
      }
    } catch (error: unknown) {
      // 中止済みの参加処理は、終了後の画面や次の参加を書き換えない（SOCAIAGENT-1060）
      if (aborted()) return
      setStatus('error')
      setErrorMessage(parseMediaError(error))
      cleanupConnection()
    }
  }

  /**
   * エラー画面の「再接続する」（SOCAIAGENT-1061）。元のセッションを閉じてから参加し直す。
   * そのまま参加すると元のセッションが in_progress のまま残り、枠を塞ぐ。閉じられなくても参加は続ける。
   */
  const handleReconnect = async () => {
    const previous = sessionRef.current
    const currentUser = userRef.current
    if (previous && currentUser) await finishAbandonedSession(previous.id, currentUser.user_id)
    await handleJoin()
  }

  const handleStop = async (forced = false, limitReached = false) => {
    if (stoppingRef.current) return
    stoppingRef.current = true
    // 接続中の参加処理を中止させる（SOCAIAGENT-1060）
    joinGenerationRef.current++
    discardBargeInRecording()
    audioGenerationRef.current++
    stopAudioPlayback()
    const videoBlob = await media.stopAndCollectVideoBlob()

    cleanupConnection()
    // タイマーのsetIntervalから呼ばれた場合でも最新値を読むため、stateではなくrefを使う(#926)
    const currentSession = sessionRef.current
    const currentUser = userRef.current
    if (!currentUser || !currentSession) {
      // セッションが無い(接続中など)ならレポートは作られない。待ちにせず選択画面へ戻す
      setFinishFailed(false)
      setReportStatus('idle')
      setErrorMessage(null)
      setStatus('selection')
      return
    }

    // 接続エラーのまま回答が1件も無ければ、レポートは作られない。終了だけして待たせない（SOCAIAGENT-1061）
    if (status === 'error' && !utterances.some((u) => u.role === 'user')) {
      void finishAbandonedSession(currentSession.id, currentUser.user_id)
      setFinishFailed(false)
      setStatus('finished')
      setReportStatus('idle')
      setErrorMessage(NO_ANSWER_REPORT_MESSAGE)
      return
    }

    try {
      const res = await fetch(SCORE_COMPARISON_URL)
      const data = await res.json()
      setScoresBefore(data.weight_scores ?? null)
    } catch {
      // 取得失敗時は scoresBefore=null のまま。ScoreUpdateBanner側で「スコア比較なし」と表示する(#1015)
      setScoresBefore(null)
    }

    // 終了APIを待たずに画面を先へ進める。以降の待ちでユーザーを止めないための順序(#1476)。
    setFinishFailed(false)
    setStatus('finished')
    setReportStatus('pending')
    setErrorMessage(resolveFinishOutcomeMessage({ finishFailed: false, forced, limitReached }))

    // 動画アップロードは発話保存と独立なので先に始める
    if (videoBlob) {
      const MB = 1024 * 1024
      const sizeMB = (videoBlob.size / MB).toFixed(1)
      if (videoBlob.size > 200 * MB) {
        setVideoSizeWarning(`動画サイズが ${sizeMB} MB と非常に大きいです。アップロードに時間がかかる場合があります。`)
      }
      // アップロード中に次の面接が始まったら、遅れて届いた進捗・結果は書き込まない(SOCAIAGENT-801)
      const joinGeneration = companyContextGenerationRef.current
      const isStale = () => joinGeneration !== companyContextGenerationRef.current
      setVideoUploadStatus('uploading')
      setVideoUploadProgress(0)
      interviewApi.uploadVideo(
        currentSession.id,
        videoBlob,
        (percent) => { if (!isStale()) setVideoUploadProgress(percent) },
      )
        .then(() => { if (!isStale()) { setVideoUploadStatus('done'); setVideoSizeWarning(null) } })
        .catch((err: unknown) => {
          // 本番で録画が残らない原因を段階ごとに数える（SOCAIAGENT-843）。URL・ファイルの中身は送らない
          Sentry.captureException(err, {
            tags: { feature: 'interview_video_upload', video_upload_stage: (err as Partial<VideoUploadError> | null)?.stage ?? 'unknown' },
            extra: { size_mb: Number(sizeMB) },
          })
          if (!isStale()) setVideoUploadStatus('error')
        })
    }

    // 待ちのあいだに「もう一度練習する」と世代が進む。遅れて戻った終了処理は新しい面接へ書き込まない(SOCAIAGENT-801)
    const stopGeneration = companyContextGenerationRef.current
    const isStaleStop = () => stopGeneration !== companyContextGenerationRef.current

    // 応答待ちのターンが終わってから終了APIを呼ぶ(#1476)。
    // 画面は既に finished へ進めてあるので、ここで待ってもユーザーは止まらない。
    try {
      // 発話はサーバーがターンの中で保存する(#1969)。応答待ちのターンを飛ばして終了すると、
      // 「完了する」の後に返った /turn の発話が finishSession の後に保存され、
      // レポートが最後のやり取り抜きで生成される(#1476)。
      await inFlightTurnRef.current
      // 世代が変わっても、捕捉済みの古いセッションはサーバー上で終了させる（SOCAIAGENT-801）
      await interviewApi.finishSession(currentSession.id, currentUser.user_id)
    } catch {
      if (!isStaleStop()) {
        // 終了APIの失敗を握りつぶさず、レポート画面にエラーと再試行手段を出す(#1015)。
        // 生成ジョブは入っていないので、ポーリングは終了の再試行が成功してから始める（SOCAIAGENT-1064）
        setFinishFailed(true)
        setErrorMessage(resolveFinishOutcomeMessage({ finishFailed: true, forced, limitReached }))
      }
      return
    }
    if (!isStaleStop()) {
      // ポーリングは終了API（=レポート生成のキュー投入）の後に始める。
      // 先に始めるとタイムアウトの3分が生成開始前から減り始める。
      startReportPolling(currentSession.id, currentUser.user_id)
    }
  }

  /** finishSession失敗時にレポート画面から再試行するための関数(#1015) */
  const retryFinish = async () => {
    const currentSession = sessionRef.current
    const currentUser = userRef.current
    if (!currentSession || !currentUser || finishRetryingRef.current) return
    finishRetryingRef.current = true
    setFinishRetrying(true)
    // 待ちのあいだに「もう一度練習する」と世代が進む。遅れた結果で新しい面接を書き換えない（SOCAIAGENT-1064）
    const generation = companyContextGenerationRef.current
    const isStale = () => generation !== companyContextGenerationRef.current
    try {
      await interviewApi.finishSession(currentSession.id, currentUser.user_id)
      if (isStale()) return
      setFinishFailed(false)
      setErrorMessage(null)
      // 終了できた＝生成ジョブが入ったので、ここからレポートを待つ（SOCAIAGENT-1064）
      startReportPolling(currentSession.id, currentUser.user_id)
    } catch {
      if (isStale()) return
      setFinishFailed(true)
      setErrorMessage(resolveFinishOutcomeMessage({ finishFailed: true, forced: false }))
    } finally {
      if (!isStale()) {
        finishRetryingRef.current = false
        setFinishRetrying(false)
      }
    }
  }

  return {
    errorMessage,
    turnFailed,
    utterances,
    partialUser,
    partialAi,
    remainingSeconds,
    elapsedSeconds,
    currentQuestionIndex,
    totalQuestionCount,
    questionElapsedSeconds,
    isDeepeningQuestion,
    questionCategory,
    sessionWarningShown,
    session,
    report,
    reportStatus,
    reportProgress,
    reportFailedByServer,
    reportStartedAt,
    reportRetryError,
    retryReportPolling,
    emailSending,
    emailSent,
    emailError,
    aiLevel,
    aiSpeaking,
    studentPauseCount,
    avatarGender,
    captionsVisible,
    setCaptionsVisible,
    handsFreeMode,
    setHandsFreeMode,
    bargeInEnabled,
    setBargeInEnabled,
    bargeInStatus,
    realtimeMode,
    questionCutOff,
    retryRealtimeQuestion: () => { realtimeRef.current?.retryQuestion() },
    questionPlaying,
    consentDialogOpen,
    setConsentDialogOpen,
    consentGiven,
    setConsentGiven,
    isRecording,
    turnPending,
    videoUploadStatus,
    videoUploadProgress,
    videoSizeWarning,
    scoresBefore,
    scoresAfter,
    finishFailed,
    finishRetrying,
    utteranceSaveFailed,
    voiceDegradeText: voiceDegradeBannerText(voiceDegradeReason),
    textContinueMode,
    sendTurnText: async (answerText: string) => {
      if (stoppingRef.current) return
      if (realtimeRef.current) {
        await realtimeRef.current.sendText(answerText)
        return
      }
      await sendTurnText(answerText)
    },
    retryFinish,
    transcriptEndRef,
    handleJoin,
    handleJoinWithConsent,
    handleReconnect,
    handleStop,
    startRecording: () => {
      if (stoppingRef.current) return
      if (realtimeRef.current) realtimeRef.current.beginAnswer()
      else startRecording()
    },
    stopRecording: () => {
      if (stoppingRef.current) return
      if (realtimeRef.current) void realtimeRef.current.endAnswer()
      else stopRecording()
    },
    sendReportEmail,
  }
}
