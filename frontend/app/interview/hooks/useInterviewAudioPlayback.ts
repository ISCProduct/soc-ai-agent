'use client'

import { useRef, useState } from 'react'
import { measureLevel, setAiAudioMeter } from '@/lib/interview/ai-audio-meter'
import { applyAudioOutput } from '@/lib/interview/audio-output'

/**
 * 面接官の応答音声の再生と、リップシンク用の音量（aiLevel）。
 * 自然終了・割り込み・面接終了は同じクリーンアップに通す。
 */
export function useInterviewAudioPlayback() {
  const [aiLevel, setAiLevel] = useState(0)
  const [aiSpeaking, setAiSpeaking] = useState(false)
  const [questionPlaying, setQuestionPlaying] = useState(false)
  const aiAudioCtxRef = useRef<AudioContext | null>(null)
  const stopPlaybackRef = useRef<(() => void) | null>(null)
  const playingQuestionRef = useRef<HTMLAudioElement | null>(null)
  /** playAudioBlob の世代。cleanupConnection で increment し、古い再生を破棄する */
  const audioGenerationRef = useRef(0)
  const aiSpeakingRef = useRef(false)

  // ref と state を常に同期（VAD の stale closure 対策）
  const noteAiSpeaking = (v: boolean) => { aiSpeakingRef.current = v; setAiSpeaking(v) }
  const stopAudioPlayback = () => stopPlaybackRef.current?.()

  /**
   * ターンの応答音声を再生する。
   * gen は「リクエストを投げた時点」の音声世代で、呼び出し側から引き継ぐ(#1501)。
   * ここで audioGenerationRef を読むと、応答待ちの間に「完了する」で
   * cleanupConnection が世代を進めていても更新後の値を読むため stale 判定を通過し、
   * レポート画面へ遷移した後に面接官の音声が鳴り出す。
   */
  const playAudioBlob = (blob: Blob, gen: number): Promise<void> => {
    // 終了済み（または次のターンに切り替わった後）なら、再生を始めない
    if (gen !== audioGenerationRef.current) return Promise.resolve()
    stopAudioPlayback()
    const url = URL.createObjectURL(blob)
    const el = new Audio()
    el.src = url
    noteAiSpeaking(true)

    let rafId: number | null = null
    let source: MediaElementAudioSourceNode | null = null
    let analyser: AnalyserNode | null = null

    return new Promise<void>((resolve) => {
      const notePlaying = (playing: boolean) => {
        playingQuestionRef.current = playing ? el : null
        setQuestionPlaying(playing)
      }
      const cleanup = () => {
        if (stopPlaybackRef.current !== cleanup) return
        stopPlaybackRef.current = null
        el.onended = null
        el.onerror = null
        el.onplaying = null
        el.onwaiting = null
        el.pause()
        if (rafId !== null) cancelAnimationFrame(rafId)
        source?.disconnect?.()
        analyser?.disconnect?.()
        setAiLevel(0)
        noteAiSpeaking(false)
        notePlaying(false)
        setAiAudioMeter(null)
        URL.revokeObjectURL(url)
        el.removeAttribute('src')
        el.load()
        resolve()
      }
      stopPlaybackRef.current = cleanup
      const isCurrent = () => stopPlaybackRef.current === cleanup && gen === audioGenerationRef.current

      const start = async () => {
        try {
          if (!aiAudioCtxRef.current || aiAudioCtxRef.current.state === 'closed') {
            aiAudioCtxRef.current = new AudioContext()
          }
          const ctx = aiAudioCtxRef.current
          // 準備画面で選んだスピーカーから鳴らす（#2634）
          await applyAudioOutput(ctx)
          if (!isCurrent()) return
          await ctx.resume()
          if (!isCurrent()) return

          source = ctx.createMediaElementSource(el)
          const meter = ctx.createAnalyser()
          analyser = meter
          meter.fftSize = 512
          meter.smoothingTimeConstant = 0.6
          source.connect(meter)
          meter.connect(ctx.destination)

          const timeData = new Uint8Array(meter.fftSize)
          const trackLevel = () => {
            setAiLevel(measureLevel(meter, timeData))
            rafId = requestAnimationFrame(trackLevel)
          }
          // Live2D は描画側で出力遅延ぶん口の動きを遅らせる。
          const meterBuf = new Uint8Array(meter.fftSize)
          setAiAudioMeter({
            read: () => measureLevel(meter, meterBuf),
            latencySec: (ctx.outputLatency || 0) + (ctx.baseLatency || 0),
          })
          rafId = requestAnimationFrame(trackLevel)
        } catch (err) {
          console.warn('[Interview] AudioContext routing unavailable; playing via element output', err)
        }

        if (!isCurrent()) return
        el.onplaying = () => notePlaying(true)
        el.onwaiting = () => notePlaying(false)
        el.onended = cleanup
        el.onerror = () => {
          console.error('[Interview] AI audio element error', el.error)
          cleanup()
        }
        await el.play()
      }

      void start().catch((err) => {
        if (!isCurrent()) return
        console.error('[Interview] AI audio play() failed (check CSP media-src / autoplay)', err)
        cleanup()
      })
    })
  }

  return {
    aiLevel,
    aiSpeaking,
    setAiSpeaking: noteAiSpeaking,
    aiSpeakingRef,
    questionPlaying,
    playingQuestionRef,
    aiAudioCtxRef,
    audioGenerationRef,
    playAudioBlob,
    stopAudioPlayback,
  }
}
