'use client'

import { useLayoutEffect, useState, type ReactNode, type RefCallback, type RefObject } from 'react'
import { Box } from '@mui/material'

import { NIGHT_SURFACE_ATTR } from '@/lib/student-theme'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { CALL, callColorVars } from '../callTokens'
import { setInterviewSessionActive } from '../sessionChrome'
import type { Utterance } from '../types'
import ControlBar, { type SidePanelKind } from './session/ControlBar'
import EndConfirmDialog from './session/EndConfirmDialog'
import InterviewerTile from './session/InterviewerTile'
import NoticeBanners from './session/NoticeBanners'
import QuestionCaption from './session/QuestionCaption'
import SelfView from './session/SelfView'
import SidePanel from './session/SidePanel'
import StatusOverlay from './session/StatusOverlay'
import TextAnswerBar from './session/TextAnswerBar'
import { deriveTranscriptView, sessionWarningText, urgencyOf } from './session/sessionDerive'
import { talkDisabled, turnPhaseOf } from './session/turnPhase'

export interface SessionScreenProps {
  status: string
  companyName: string
  userName: string
  isActive: boolean
  isConnected: boolean
  remainingSeconds: number
  sessionWarningShown: boolean
  currentQuestionIndex: number
  totalQuestionCount: number
  questionProgress: number
  questionRemainingSeconds: number
  questionRemainingLabel: string
  isDeepeningQuestion: boolean
  questionCategory: string | null
  avatarGender: 'male' | 'female'
  aiLevel: number
  aiSpeaking: boolean
  /** 学生の発話の区切りの回数。変わるたびに面接官が相槌を打つ。 */
  studentPauseCount?: number
  cameraEnabled: boolean
  captionsVisible: boolean
  handsFreeMode: boolean
  canBargeIn?: boolean
  bargeIn?: React.ComponentProps<typeof QuestionCaption>['bargeIn']
  utterances: Utterance[]
  partialAi: string
  partialUser: string
  isRecording: boolean
  turnPending: boolean
  errorMessage: string | null
  /** 発話保存が再試行しても失敗したか。true なら「記録できていない」ことを画面に出す（#1476） */
  utteranceSaveFailed?: boolean
  /** 回答の送信が失敗している間 true。面接を止めずに知らせる（SOCAIAGENT-800） */
  turnFailed?: boolean
  /** 面接官の質問が途中で切れた。完了した質問としては進めない */
  questionCutOff?: boolean
  onRetryQuestion?: () => void
  /** 音声縮退・テキスト継続の案内（#1831） */
  voiceDegradeText?: string | null
  textContinueMode?: boolean
  /** video 要素がマウントした瞬間にストリームをアタッチするための callback ref（page.tsx 側で理由を解説） */
  sessionVideoCallbackRef: RefCallback<HTMLVideoElement>
  transcriptEndRef: RefObject<HTMLDivElement | null>
  /** 親コンポーネントが保持する ConsentDialog インスタンス（LOBBY / SESSION 画面で共有） */
  consentDialog: ReactNode
  onToggleCamera: () => void
  onToggleCaptions: () => void
  onToggleHandsFree: () => void
  onStartRecording: () => void
  onStopRecording: () => void
  onSubmitTextAnswer?: (text: string) => void
  /** エラー時の「再接続する」。元のセッションを終了してから参加し直す（SOCAIAGENT-1061） */
  onJoin: () => void
  onStop: (forced: boolean) => void
}

/**
 * 面接中（通話画面）。部品を並べて状態を渡すだけの presentational component。
 * VAD・MediaRecorder・AudioContext・タイマー等の状態管理は親（page-content）が行い、
 * 状態から表示への変換は session/ 配下の純関数（sessionDerive / turnPhase）にある。
 */
export default function SessionScreen(props: SessionScreenProps) {
  const { mode } = useStudentTheme()
  const { status, companyName, isConnected, remainingSeconds, currentQuestionIndex } = props

  // 面接セッション中は学生下部ナビを隠す（#1569）。SelectionScreen/LobbyScreen は
  // 同じ /interview パス上の別 status なので、ここでは「このコンポーネントが
  // マウントされている間」を「セッション中」として扱う。
  // 描画の前に立てる。後だと学生画面の上部の帯が1回だけ残り、通話画面が下にずれる（SOCAIAGENT-851）。
  useLayoutEffect(() => {
    setInterviewSessionActive(true)
    return () => setInterviewSessionActive(false)
  }, [])

  const [openPanel, setOpenPanel] = useState<SidePanelKind | null>(null)
  const [endConfirmOpen, setEndConfirmOpen] = useState(false)

  const { currentQuestionText } = deriveTranscriptView(props.utterances, props.partialAi, props.partialUser)
  const phase = turnPhaseOf(props)
  const chipLabel = props.isDeepeningQuestion ? '深掘り質問' : props.questionCategory

  return (
    // 暗い面なので、フォーカスの枠を明るい色にする（NIGHT_SURFACE_ATTR。#2219）
    <Box {...NIGHT_SURFACE_ATTR} sx={{ ...callColorVars(mode), height: '100vh', '@supports (height: 100dvh)': { height: '100dvh' }, width: '100%', display: 'flex', flexDirection: 'column', overflow: 'hidden', bgcolor: CALL.stage, color: CALL.ink }}>
      {/* 送信失敗は接続中だけ出す。接続エラーは StatusOverlay が errorMessage を出すので重ねない。発話保存の失敗は接続前から残すため、同じ絞り込みはしない。 */}
      <NoticeBanners
        warningText={isConnected ? sessionWarningText(props.sessionWarningShown, remainingSeconds) : null}
        sessionEnded={remainingSeconds <= 0}
        utteranceSaveFailed={!!props.utteranceSaveFailed}
        voiceDegradeText={props.voiceDegradeText}
        turnFailed={!!props.turnFailed && status === 'connected'}
        questionCutOff={!!props.questionCutOff && status === 'connected'}
        onRetryQuestion={props.onRetryQuestion}
        retryDisabled={props.turnPending}
        errorText={isConnected ? props.errorMessage : null}
      />

      <Box sx={{ position: 'relative', flex: 1, minHeight: 0, display: 'flex', gap: 1.5, p: 1.5 }}>
        <InterviewerTile
          nameTag={`${companyName || 'AI面接練習'} 面接官`}
          avatarGender={props.avatarGender}
          aiLevel={props.aiLevel}
          aiSpeaking={props.aiSpeaking}
          isConnected={isConnected}
          turnPending={props.turnPending}
          studentPauseCount={props.studentPauseCount ?? 0}
          recording={props.isRecording}
          chipLabel={chipLabel}
          isDeepening={props.isDeepeningQuestion}
        >
          <SelfView userName={props.userName} cameraEnabled={props.cameraEnabled} videoRef={props.sessionVideoCallbackRef} />
          <QuestionCaption
            phase={phase}
            captionsVisible={props.captionsVisible}
            questionText={currentQuestionText}
            questionProgress={props.questionProgress}
            questionRemainingLabel={props.questionRemainingLabel}
            urgency={urgencyOf(props.questionRemainingSeconds)}
            bargeIn={isConnected ? props.bargeIn : undefined}
            anchorRef={props.transcriptEndRef}
          />
          <StatusOverlay status={status} errorMessage={props.errorMessage} onReconnect={props.onJoin} />
        </InterviewerTile>
        {openPanel && <SidePanel kind={openPanel} utterances={props.utterances} onClose={() => setOpenPanel(null)} />}
      </Box>

      <ControlBar
        currentQuestionIndex={currentQuestionIndex}
        totalQuestionCount={props.totalQuestionCount}
        remainingSeconds={remainingSeconds}
        phase={phase}
        talkDisabled={talkDisabled({ ...props, isConnected })}
        isConnected={isConnected}
        cameraEnabled={props.cameraEnabled}
        captionsVisible={props.captionsVisible}
        handsFreeMode={props.handsFreeMode}
        openPanel={openPanel}
        onToggleCamera={props.onToggleCamera}
        onToggleCaptions={props.onToggleCaptions}
        onToggleHandsFree={props.onToggleHandsFree}
        onTogglePanel={(kind) => setOpenPanel((cur) => (cur === kind ? null : kind))}
        onStartRecording={props.onStartRecording}
        onStopRecording={props.onStopRecording}
        onRequestEnd={() => setEndConfirmOpen(true)}
      />

      {props.textContinueMode && props.onSubmitTextAnswer && (
        <TextAnswerBar
          disabled={!isConnected || props.turnPending || props.isRecording || props.aiSpeaking || !!props.questionCutOff}
          onSubmit={props.onSubmitTextAnswer}
        />
      )}

      <EndConfirmDialog
        open={endConfirmOpen}
        currentQuestionIndex={currentQuestionIndex}
        onContinue={() => setEndConfirmOpen(false)}
        onConfirmEnd={() => {
          setEndConfirmOpen(false)
          props.onStop(false)
        }}
      />
      {props.consentDialog}
    </Box>
  )
}
