'use client'

import { useEffect, useEffectEvent, useState, type RefObject } from 'react'
import type { InterviewStatus } from '../types'
import { confirmBargeIn, initialVadState, stepBargeIn, stepVad, type BargeInCandidate } from '../lib/vadDecision'
import { createBargeInAudio, type BargeInRecording, type BargeInStatus } from '../lib/bargeInAudio'

// しきい値・時間定数は lib/vadDecision.ts に集約した。
// 判定を純粋関数にして、実音声なしで境界を検証できるようにしている。
export {
  SILENCE_MS,
  MIN_RECORDING_MS,
  CONFIRM_MS,
  WARMUP_FRAMES,
} from '../lib/vadDecision'

type UseHandsFreeVadArgs = {
  enabled: boolean
  bargeInEnabled: boolean
  bargeInSupported: boolean
  status: InterviewStatus
  audioContextRef: RefObject<AudioContext | null>
  streamRef: RefObject<MediaStream | null>
  isRecording: boolean
  turnPending: boolean
  isRecordingRef: RefObject<boolean>
  turnPendingRef: RefObject<boolean>
  aiSpeakingRef: RefObject<boolean>
  playingQuestionRef: RefObject<HTMLAudioElement | null>
  stoppingRef: RefObject<boolean>
  micEnabled: boolean
  startRecording: () => void
  startBargeInRecording: (recording: BargeInRecording) => boolean
  discardBargeInRecording: () => boolean
  stopRecording: () => void
  /** 発話が確定しなかった録音を送らずに捨てる。 */
  discardRecording: () => void
  /** 発話中の区切り（息継ぎ）。面接官の相槌に使う。 */
  onPause?: () => void
}

/**
 * ハンズフリー VAD: 音声検知で自動録音開始・停止。
 * stream / recording フラグの refs は呼び出し側が所有する。
 *
 * 判定そのものは lib/vadDecision.ts の純粋関数が行う。
 * ここは AudioContext から RMS を取り出して結果を実行するだけに留める。
 */
export function useHandsFreeVad({
  enabled,
  bargeInEnabled,
  bargeInSupported,
  status,
  audioContextRef,
  streamRef,
  isRecording,
  turnPending,
  isRecordingRef,
  turnPendingRef,
  aiSpeakingRef,
  playingQuestionRef,
  stoppingRef,
  micEnabled,
  startRecording,
  startBargeInRecording,
  discardBargeInRecording,
  stopRecording,
  discardRecording,
  onPause,
}: UseHandsFreeVadArgs) {
  const [bargeInStatus, setBargeInStatus] = useState<BargeInStatus>('loading')
  // 回答し直しが始まったら、その回答の失敗案内を消す。文字回答の送信も含め、
  // 停止した AudioWorklet は再開しないので割り込み不可の状態を残す。
  if (bargeInStatus === 'recordingFailed' && (isRecording || turnPending)) {
    setBargeInStatus('unavailable')
  }
  // トグル操作で音声グラフを作り直さず、継続中の録音を保持する。
  const canListen = useEffectEvent(() => enabled && micEnabled && !stoppingRef.current)
  const bargeInTarget = useEffectEvent(() =>
    bargeInEnabled && micEnabled && !stoppingRef.current && !turnPendingRef.current && !isRecordingRef.current
      ? playingQuestionRef.current
      : null,
  )
  const beginBargeIn = useEffectEvent(startBargeInRecording)
  const onCaptureFailure = useEffectEvent(discardBargeInRecording)
  const start = useEffectEvent(startRecording)
  const stop = useEffectEvent(stopRecording)
  const discard = useEffectEvent(discardRecording)
  const pause = useEffectEvent(() => onPause?.())

  useEffect(() => {
    if (status !== 'connected') return
    let disposed = false
    let rafId: number | undefined
    let source: MediaStreamAudioSourceNode | undefined
    let node: AudioWorkletNode | undefined
    let clearBuffer: (() => void) | undefined

    const disconnectCapture = () => {
      if (node) {
        node.port.onmessage = null
        node.port.close()
        source?.disconnect(node)
        node.disconnect()
        node = undefined
      }
      clearBuffer?.()
    }

    const setup = async () => {
      // 参加操作で resume 済みの AudioContext を使う。マイクは出力に接続しない。
      const audioCtx = audioContextRef.current
      const stream = streamRef.current
      if (!audioCtx || !stream?.getAudioTracks().length) throw new Error('Microphone unavailable')
      source = audioCtx.createMediaStreamSource(stream)
      const analyser = audioCtx.createAnalyser()
      analyser.fftSize = 512
      source.connect(analyser)
      const buf = new Float32Array(analyser.fftSize)
      const capture = createBargeInAudio(Math.min(audioCtx.sampleRate, 16000))
      clearBuffer = capture.clear
      let vad = initialVadState()
      let candidate: BargeInCandidate | null = null
      let question: HTMLAudioElement | null = null

      const tick = () => {
        rafId = requestAnimationFrame(tick)
        if (stoppingRef.current) return
        if (!isRecordingRef.current) {
          if (vad.recording) vad = { ...initialVadState(), noiseFloor: vad.noiseFloor, observed: vad.observed }
        }
        analyser.getFloatTimeDomainData(buf)
        const rms = Math.sqrt(buf.reduce((s, v) => s + v * v, 0) / buf.length)
        const now = performance.now()

        const target = node ? bargeInTarget() : null
        if (target !== question) {
          candidate = null
          question = target
        }
        if (target) {
          const result = stepBargeIn(candidate, { rms, now, noiseFloor: vad.noiseFloor })
          candidate = result.candidate
          if (result.confirmed) {
            const recording = capture.start()
            if (recording) {
              if (beginBargeIn(recording)) vad = confirmBargeIn(vad, now)
              else recording.discard()
            }
          }
          return
        }

        // 読み上げを暗騒音に取り込まない。手動停止は割り込み回答でも使える。
        if (aiSpeakingRef.current) return
        const canStart = canListen() && !isRecordingRef.current && !turnPendingRef.current
        const { state, action } = stepVad(vad, { rms, now, canStart })
        vad = state
        switch (action) {
          case 'start': start(); break
          case 'stop': stop(); break
          case 'discard': discard(); break
          case 'pause': pause(); break
        }
      }
      rafId = requestAnimationFrame(tick)

      // Realtime の実験経路では既存のハンズフリー判定だけを使う。
      if (!bargeInSupported) {
        setBargeInStatus('unavailable')
        return
      }
      await audioCtx.audioWorklet.addModule('/interview/mic-pcm.js')
      if (disposed) return
      const worklet = new AudioWorkletNode(audioCtx, 'interview-mic-pcm', {
        channelCount: 1, channelCountMode: 'explicit', numberOfOutputs: 0,
      })
      node = worklet
      let ready = false
      worklet.port.onmessage = (event: MessageEvent<Int16Array>) => {
        if (capture.push(event.data, bargeInTarget() !== null) && !stoppingRef.current) stop()
        if (!ready) {
          ready = true
          setBargeInStatus('ready')
        }
      }
      worklet.onprocessorerror = () => {
        disconnectCapture()
        setBargeInStatus(onCaptureFailure() ? 'recordingFailed' : 'unavailable')
      }
      source.connect(worklet)
    }

    void Promise.resolve().then(() => {
      if (disposed) return
      setBargeInStatus('loading')
      return setup()
    }).catch(() => {
      if (disposed) return
      disconnectCapture()
      setBargeInStatus('unavailable')
    })
    return () => {
      disposed = true
      if (rafId !== undefined) cancelAnimationFrame(rafId)
      disconnectCapture()
      source?.disconnect()
    }
  }, [status, bargeInSupported, streamRef, audioContextRef, aiSpeakingRef, isRecordingRef, turnPendingRef])

  return bargeInStatus
}
