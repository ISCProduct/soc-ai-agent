'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import type { InterviewStatus } from '../types'
import { shouldStartInterviewMediaPreview } from './mediaPreviewGate'
import { setAudioOutputId } from '@/lib/interview/audio-output'
import {
  MEDIA_CONSTRAINTS,
  buildMediaConstraints,
  classifyMediaErrorKind,
  isStreamUsable,
  mediaErrorMessage,
} from '../lib/mediaStream'

// 制約は lib/mediaStream.ts に集約した。既存の import 先を壊さないため再輸出する。
export { MEDIA_CONSTRAINTS }

type UseInterviewMediaArgs = {
  loading: boolean
  status: InterviewStatus
}

/**
 * カメラ/マイクストリームと video 要素 refs を一箇所で所有する。
 * sessionVideoCallbackRef は status 更新後に video がマウントされるケース用。
 */
export function useInterviewMedia({ loading, status }: UseInterviewMediaArgs) {
  const [micEnabled, setMicEnabled] = useState(true)
  const [cameraEnabled, setCameraEnabled] = useState(true)
  const [lobbyPermissionError, setLobbyPermissionError] = useState<string | null>(null)
  // 準備画面で選んだ機器（#2634）。'' は既定の機器。
  // 取得（acquireStream）は再生成しない callback なので、最新値は ref からも読めるようにする。
  const [micId, setMicId] = useState('')
  const [cameraId, setCameraId] = useState('')
  const [speakerId, setSpeakerId] = useState('')
  const deviceIdsRef = useRef({ mic: '', camera: '' })
  // 準備画面のプレビューに繋いだストリーム。音量メーターと機器一覧の取得のきっかけに使う。
  const [lobbyStream, setLobbyStream] = useState<MediaStream | null>(null)

  const streamRef = useRef<MediaStream | null>(null)
  // getUserMedia の同時実行を1本にまとめる。
  // ロビープレビューの effect と handleStart の ensureStream() は
  // status の変化を挟んでほぼ同時に走るため、まとめないと
  // 取り残したストリームがデバイスを掴み続ける。
  const acquiringRef = useRef<Promise<MediaStream> | null>(null)
  const lobbyVideoRef = useRef<HTMLVideoElement | null>(null)
  const sessionVideoRef = useRef<HTMLVideoElement | null>(null)
  // video 要素がマウントした瞬間にストリームをアタッチするための callback ref。
  // useEffect([status]) では DOM コミット前に status が更新されるため srcObject が設定されないことがある。
  const sessionVideoCallbackRef = useCallback((node: HTMLVideoElement | null) => {
    sessionVideoRef.current = node
    if (node && streamRef.current) {
      node.srcObject = streamRef.current
      node.play().catch(() => undefined)
    }
  }, [])

  /**
   * ストリームを1本だけ確保する。
   *
   * 同時に呼ばれても getUserMedia は1回しか走らず、全員が同じ
   * ストリームを受け取る。これが無いと、先に代入されたストリームが
   * stop() されないまま取り残され、デバイスを掴み続ける。
   */
  const acquireStream = useCallback(async (): Promise<MediaStream> => {
    if (isStreamUsable(streamRef.current)) return streamRef.current as MediaStream
    if (acquiringRef.current) return acquiringRef.current

    const pending = (async () => {
      const { mic, camera } = deviceIdsRef.current
      let stream: MediaStream
      try {
        stream = await navigator.mediaDevices.getUserMedia(buildMediaConstraints(mic, camera))
      } catch (err: unknown) {
        // 選んだ機器が抜かれた等で取れないときは、既定の機器で取り直す
        const name = (err as { name?: unknown } | null)?.name
        if ((!mic && !camera) || (name !== 'OverconstrainedError' && name !== 'NotFoundError')) throw err
        deviceIdsRef.current = { mic: '', camera: '' }
        setMicId('')
        setCameraId('')
        stream = await navigator.mediaDevices.getUserMedia(MEDIA_CONSTRAINTS)
      }
      // 待っている間に別経路が使えるストリームを確保していたら、
      // 今取得したほうを捨てる。掴みっぱなしを作らない。
      const existing = streamRef.current
      if (existing && existing !== stream && isStreamUsable(existing)) {
        stream.getTracks().forEach((t) => t.stop())
        return existing
      }
      // 死んだストリームが残っていれば明示的に解放してから置き換える。
      if (existing && existing !== stream) {
        existing.getTracks().forEach((t) => t.stop())
      }
      streamRef.current = stream
      return stream
    })()

    acquiringRef.current = pending
    try {
      return await pending
    } finally {
      if (acquiringRef.current === pending) acquiringRef.current = null
    }
  }, [])

  const videoRecorderRef = useRef<MediaRecorder | null>(null)
  const videoChunksRef = useRef<Blob[]>([])

  // Lobby camera preview — 選択画面では getUserMedia しない（遷移直後の遅延を避ける）
  useEffect(() => {
    if (!shouldStartInterviewMediaPreview({ loading, status })) return
    let cancelled = false
    const startPreview = async () => {
      try {
        // 取得は acquireStream に一本化する。ここで直接 getUserMedia すると
        // handleStart の ensureStream() と二重に走り、片方が取り残される。
        const stream = await acquireForLobby()
        // cancelled でもストリームは止めない。streamRef が所有しており、
        // 面接中も使い続ける。ここで止めると handleStart 側が死んだストリームを掴む。
        if (cancelled) return
        if (lobbyVideoRef.current && stream) {
          lobbyVideoRef.current.srcObject = stream
          lobbyVideoRef.current.play().catch(() => undefined)
        }
        setLobbyStream(stream)
        setLobbyPermissionError(null)
      } catch (err: unknown) {
        if (cancelled) return
        setLobbyPermissionError(await classifyMediaError(err))
      }
    }
    void startPreview()
    return () => {
      cancelled = true
      // stream は面接中再利用のため streamRef に残す
    }
  }, [loading, status])

  // Attach stream to session video when connected
  useEffect(() => {
    if (status === 'connected' && sessionVideoRef.current && streamRef.current) {
      sessionVideoRef.current.srcObject = streamRef.current
      sessionVideoRef.current.play().catch(() => undefined)
    }
  }, [status])

  /**
   * カメラとマイクを1つずつ取り直し、権限で拒否されたものの名前を返す。
   * 使用中や未検出は権限の問題ではないので挙げない。
   */
  const findBlockedDevices = async (): Promise<string[]> => {
    const blocked: string[] = []
    for (const [label, constraints] of [
      ['カメラ', { video: true }],
      ['マイク', { audio: true }],
    ] as const) {
      try {
        const probe = await navigator.mediaDevices.getUserMedia(constraints)
        probe.getTracks().forEach((t) => t.stop())
      } catch (probeErr) {
        if (classifyMediaErrorKind(probeErr) === 'denied') blocked.push(label)
      }
    }
    return blocked
  }

  const classifyMediaError = async (err: unknown): Promise<string> => {
    const kind = classifyMediaErrorKind(err)
    if (kind !== 'denied') return mediaErrorMessage(kind)

    // 権限拒否と分かっている場合だけ、どちらが拒否されたのかを個別に確かめる。
    // デバイス使用中など他の失敗でここへ来ると、この問い合わせも失敗して
    // 「許可したのに権限エラー」と誤表示する原因になる。
    const blocked = await findBlockedDevices()
    return mediaErrorMessage('denied', blocked.length > 0 ? blocked.join('と') : undefined)
  }

  /**
   * 準備画面用の取得。
   *
   * 初めて開いて許可ダイアログに答えた回だけ、許可したのに拒否扱いで失敗し、
   * リロードすると直る不具合があった (#2633)。拒否扱いで失敗しても、
   * 個別に確かめてどちらも拒否されていなければ、もう一度だけ取り直す。
   */
  const acquireForLobby = async (): Promise<MediaStream> => {
    try {
      return await acquireStream()
    } catch (err: unknown) {
      if (classifyMediaErrorKind(err) !== 'denied') throw err
      if ((await findBlockedDevices()).length > 0) throw err
      return acquireStream()
    }
  }

  /** ページリロードせず getUserMedia を再実行する（会社選択状態を維持）。 */
  const retryLobbyPreview = async () => {
    setLobbyPermissionError(null)
    if (streamRef.current) {
      streamRef.current.getTracks().forEach((t) => t.stop())
      streamRef.current = null
    }
    // 進行中の取得があれば、その結果を掴まないよう捨てる
    acquiringRef.current = null
    try {
      const stream = await acquireForLobby()
      // 取り直したトラックにも、今のオン／オフを引き継ぐ
      stream.getAudioTracks().forEach((t) => { t.enabled = micEnabled })
      stream.getVideoTracks().forEach((t) => { t.enabled = cameraEnabled })
      setLobbyStream(stream)
      // エラー UI 解除後に video がマウントされるのを待つ
      await new Promise<void>((resolve) => {
        requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
      })
      if (lobbyVideoRef.current) {
        lobbyVideoRef.current.srcObject = stream
        await lobbyVideoRef.current.play().catch(() => undefined)
      }
    } catch (err: unknown) {
      setLobbyPermissionError(await classifyMediaError(err))
    }
  }

  /** 準備画面でマイク／カメラを選び直す。今のストリームを止めて、選んだ機器で取り直す。 */
  const selectInputDevice = async (kind: 'mic' | 'camera', id: string) => {
    deviceIdsRef.current = { ...deviceIdsRef.current, [kind]: id }
    if (kind === 'mic') setMicId(id)
    else setCameraId(id)
    await retryLobbyPreview()
  }

  const selectSpeaker = (id: string) => {
    setAudioOutputId(id)
    setSpeakerId(id)
  }

  const ensureStream = async (): Promise<MediaStream> => {
    try {
      return await acquireStream()
    } catch (err: unknown) {
      // 呼び出し側 (parseMediaError) が種別で分岐できるよう名前を残す。
      // 使用中 (busy) を権限拒否に丸めない。
      const kind = classifyMediaErrorKind(err)
      if (kind === 'denied') throw new Error('NotAllowedError')
      if (kind === 'notfound') throw new Error('NotFoundError')
      if (kind === 'busy') throw new Error('NotReadableError')
      throw err
    }
  }

  const stopStream = () => {
    setLobbyStream(null)
    // 進行中の取得結果が後から streamRef に入るのを防ぐ。
    // これが無いと、停止したつもりのストリームが残って次回の取得を妨げる。
    const pending = acquiringRef.current
    acquiringRef.current = null
    if (pending) {
      void pending
        .then((s) => {
          s.getTracks().forEach((t) => t.stop())
          // 遅れて代入された参照も外す。残すと次回「使えないストリーム」を
          // 掴んだ状態から始まる。
          if (streamRef.current === s) streamRef.current = null
        })
        .catch(() => {})
    }
    if (streamRef.current) {
      streamRef.current.getTracks().forEach(t => t.stop())
      streamRef.current = null
    }
  }

  const startVideoRecording = (stream: MediaStream) => {
    try {
      const mimeType = MediaRecorder.isTypeSupported('video/webm;codecs=vp9') ? 'video/webm;codecs=vp9' : 'video/webm'
      videoChunksRef.current = []
      // ビットレートを制限して 10 分録画でも約 25 MB 以内に収める
      // video: 300 kbps + audio: 32 kbps ≈ 332 kbps → 10 分 ≈ 24.9 MB
      const vr = new MediaRecorder(stream, {
        mimeType,
        videoBitsPerSecond: 300_000,
        audioBitsPerSecond: 32_000,
      })
      vr.ondataavailable = (e) => { if (e.data.size > 0) videoChunksRef.current.push(e.data) }
      vr.start(1000)
      videoRecorderRef.current = vr
    } catch { /* camera unavailable — skip recording */ }
  }

  const stopAndCollectVideoBlob = async (): Promise<Blob | null> => {
    const vr = videoRecorderRef.current
    let videoBlob: Blob | null = null
    if (vr && vr.state !== 'inactive') {
      await new Promise<void>((resolve) => {
        vr.onstop = () => resolve()
        vr.stop()
      })
      if (videoChunksRef.current.length > 0) {
        videoBlob = new Blob(videoChunksRef.current, { type: 'video/webm' })
      }
      videoRecorderRef.current = null
      videoChunksRef.current = []
    }
    return videoBlob
  }

  /**
   * 参加時にマイク・カメラをオンへ戻す。表示の状態だけでなく実トラックも揃える（SOCAIAGENT-1059）。
   * 準備画面でオフにしたトラックは同じストリームのまま面接へ持ち込まれるため、状態だけ戻すと送られない。
   */
  const enableAllTracks = (stream: MediaStream) => {
    stream.getTracks().forEach((t) => { t.enabled = true })
    setMicEnabled(true)
    setCameraEnabled(true)
  }

  const toggleMic = () => {
    if (!streamRef.current) return
    const next = !micEnabled
    streamRef.current.getAudioTracks().forEach(t => { t.enabled = next })
    setMicEnabled(next)
  }

  const toggleCamera = () => {
    if (!streamRef.current) return
    const next = !cameraEnabled
    streamRef.current.getVideoTracks().forEach(t => { t.enabled = next })
    setCameraEnabled(next)
  }

  return {
    streamRef,
    lobbyVideoRef,
    sessionVideoRef,
    sessionVideoCallbackRef,
    micEnabled,
    cameraEnabled,
    setMicEnabled,
    setCameraEnabled,
    lobbyPermissionError,
    setLobbyPermissionError,
    toggleMic,
    toggleCamera,
    enableAllTracks,
    ensureStream,
    stopStream,
    startVideoRecording,
    stopAndCollectVideoBlob,
    retryLobbyPreview,
    lobbyStream,
    micId,
    cameraId,
    speakerId,
    selectInputDevice,
    selectSpeaker,
  }
}

export type InterviewMedia = ReturnType<typeof useInterviewMedia>
