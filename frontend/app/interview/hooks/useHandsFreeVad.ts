'use client'

import { useCallback, useEffect, useRef, type MutableRefObject, type RefObject } from 'react'
import type { InterviewStatus } from '../types'
import { initialVadState, stepVad, type VadState } from '../lib/vadDecision'

// しきい値・時間定数は lib/vadDecision.ts に集約した。
// 判定を純粋関数にして、実音声なしで境界を検証できるようにしている。
export {
  SILENCE_MS,
  MIN_RECORDING_MS,
  CONFIRM_MS,
  WARMUP_FRAMES,
} from '../lib/vadDecision'

type UseHandsFreeVadArgs = {
  /**
   * ハンズフリーの自動録音 on/off。
   * false のときは isRecording 中だけ pause 検出を動かす（SOCAIAGENT-749）。
   */
  handsFreeMode: boolean
  /** ボタン録音中か。handsFreeMode がオフのときの pause 検出トリガー。 */
  isRecording: boolean
  status: InterviewStatus
  streamRef: RefObject<MediaStream | null>
  isRecordingRef: MutableRefObject<boolean>
  turnPendingRef: MutableRefObject<boolean>
  aiSpeakingRef: MutableRefObject<boolean>
  startRecording: () => void
  stopRecording: () => void
  /** 発話が確定しなかった録音を送らずに捨てる。 */
  discardRecording: () => void
  /** 発話中の区切り（息継ぎ）。面接官の相槌に使う。 */
  onPause?: () => void
}

/**
 * ハンズフリー VAD: 音声検知で自動録音開始・停止。
 * ボタン録音中も pause（息継ぎ）だけは検出する。
 * stream / recording フラグの refs は呼び出し側が所有する。
 *
 * 判定そのものは lib/vadDecision.ts の純粋関数が行う。
 * ここは AudioContext から RMS を取り出して結果を実行するだけに留める。
 */
export function useHandsFreeVad({
  handsFreeMode,
  isRecording,
  status,
  streamRef,
  isRecordingRef,
  turnPendingRef,
  aiSpeakingRef,
  startRecording,
  stopRecording,
  discardRecording,
  onPause,
}: UseHandsFreeVadArgs) {
  const startRef = useRef(startRecording)
  const stopRef = useRef(stopRecording)
  const discardRef = useRef(discardRecording)
  const pauseRef = useRef(onPause)
  startRef.current = startRecording
  stopRef.current = stopRecording
  discardRef.current = discardRecording
  pauseRef.current = onPause

  const attach = useCallback((handsFree: boolean) => {
    const stream = streamRef.current
    if (!stream || typeof AudioContext === 'undefined') return
    const audioCtx = new AudioContext()
    const source = audioCtx.createMediaStreamSource(stream)
    const analyser = audioCtx.createAnalyser()
    analyser.fftSize = 512
    source.connect(analyser)
    const buf = new Float32Array(analyser.fftSize)
    let vad: VadState = initialVadState()
    let rafId = 0

    const tick = () => {
      rafId = requestAnimationFrame(tick)
      analyser.getFloatTimeDomainData(buf)
      const rms = Math.sqrt(buf.reduce((s, v) => s + v * v, 0) / buf.length)
      const canStart =
        handsFree && !isRecordingRef.current && !turnPendingRef.current && !aiSpeakingRef.current
      // ハンズフリー時は externalRecording を渡さない。録音開始で effect をやり直さない。
      const externalRecording = handsFree ? undefined : isRecordingRef.current
      const { state, action } = stepVad(vad, { rms, now: Date.now(), canStart, externalRecording })
      vad = state
      switch (action) {
        case 'start':
          if (handsFree) startRef.current()
          break
        case 'stop':
          if (handsFree) stopRef.current()
          break
        case 'discard':
          if (handsFree) discardRef.current()
          break
        case 'pause':
          pauseRef.current?.()
          break
      }
    }

    rafId = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(rafId)
      source.disconnect()
      audioCtx.close().catch(() => {})
    }
  }, [aiSpeakingRef, isRecordingRef, streamRef, turnPendingRef])

  // ハンズフリーは isRecording の変化で作り直さない。作り直すと録音開始直後に
  // 未録音の状態へ戻り、無音での自動停止・送信ができなくなる。
  useEffect(() => {
    if (!handsFreeMode || status !== 'connected') return
    return attach(true)
  }, [attach, handsFreeMode, status])

  // ボタン録音中だけ pause を見る。こちらは録音の開始・終了で付け外す。
  useEffect(() => {
    if (handsFreeMode || !isRecording || status !== 'connected') return
    return attach(false)
  }, [attach, handsFreeMode, isRecording, status])
}
