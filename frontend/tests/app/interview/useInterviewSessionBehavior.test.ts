/**
 * @jest-environment jsdom
 */
/**
 * useInterviewSession の挙動を固定するテスト（#2569 のフック分割前に追加）。
 *
 * interviewStopTurnRace.test.ts が覆う「終了とターンの競合」以外の経路
 * （レポートポーリングの結果分岐・タイマー・メール送信・終了の再試行・質問番号の更新・
 * 音声再生・同意ダイアログ・参加失敗）を、フック本体を本番どおり動かして確かめる。
 * 差し替えるのはネットワーク（fetch）とブラウザAPIだけ。
 */
import { TextDecoder, TextEncoder } from 'util'
import { act, renderHook } from '@testing-library/react'

Object.assign(globalThis, { TextEncoder, TextDecoder })

import { interviewApi, VideoUploadError } from '@/lib/interview'
import * as Sentry from '@sentry/nextjs'

jest.mock('@sentry/nextjs', () => ({ captureException: jest.fn() }))

jest.mock('@/app/interview/hooks/useHandsFreeVad', () => ({
  useHandsFreeVad: (opts: { enabled: boolean }) => {
    ;(globalThis as { __mockVadEnabled?: boolean }).__mockVadEnabled = opts.enabled
  },
}))

import { useInterviewSession, REPORT_RETRY_FAILED_MESSAGE } from '@/app/interview/hooks/useInterviewSession'

const vadEnabled = () => (globalThis as { __mockVadEnabled?: boolean }).__mockVadEnabled === true
import { useInterviewClock } from '@/app/interview/hooks/useInterviewClock'
import { useInterviewMedia, type InterviewMedia } from '@/app/interview/hooks/useInterviewMedia'
import type { InterviewCompany, InterviewStatus, Position } from '@/app/interview/types'
import { FINISH_FAILED_MESSAGE, FORCED_STOP_MESSAGE, NO_ANSWER_REPORT_MESSAGE } from '@/app/interview/finishOutcome'
import type { User } from '@/lib/auth'

type FakeResponse = {
  ok: boolean
  status: number
  headers: { get: (name: string) => string | null }
  text: () => Promise<string>
  json: () => Promise<unknown>
  arrayBuffer: () => Promise<ArrayBuffer>
}

const jsonResponse = (body: unknown, ok = true): FakeResponse => ({
  ok,
  status: ok ? 200 : 500,
  headers: { get: () => 'application/json' },
  text: async () => JSON.stringify(body),
  json: async () => body,
  arrayBuffer: async () => new ArrayBuffer(0),
})

/** 面接ターンの応答（multipart/mixed: JSONメタ + 音声） */
const turnResponse = (
  meta: Record<string, string | boolean | number | string[]>,
  options?: { emptyAudio?: boolean },
): FakeResponse => {
  const boundary = 'turnboundary'
  const audioPart = options?.emptyAudio ? '' : 'AUDIO'
  const body =
    `--${boundary}\r\nContent-Type: application/json\r\n\r\n${JSON.stringify(meta)}\r\n` +
    `--${boundary}\r\nContent-Type: audio/mpeg\r\n\r\n${audioPart}\r\n` +
    `--${boundary}--\r\n`
  const bytes = new TextEncoder().encode(body)
  return {
    ok: true,
    status: 200,
    headers: { get: () => `multipart/mixed; boundary=${boundary}` },
    text: async () => body,
    json: async () => ({}),
    arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer,
  }
}

/** onstop を同期で呼ぶ MediaRecorder（競合は別テストで扱うので、ここでは隙間を作らない） */
class FakeMediaRecorder {
  static isTypeSupported = () => true
  state: 'inactive' | 'recording' = 'inactive'
  ondataavailable: ((e: { data: Blob }) => void) | null = null
  onstop: (() => void) | null = null
  start() {
    this.state = 'recording'
  }
  stop() {
    this.state = 'inactive'
    this.ondataavailable?.({ data: new Blob(['voice'], { type: 'audio/webm' }) })
    this.onstop?.()
  }
}

const tokenExpiringIn = (seconds: number): string =>
  `header.${btoa(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + seconds }))}.sig`

const user: User = { user_id: 7, email: 'a@example.com' } as User
const interviewCompany = { id: 1, name: 'テスト株式会社' } as InterviewCompany
const selectedPosition = { title: '総合職', category: 'general', questions: 3 } as Position

function fakeMedia(): InterviewMedia {
  const track = { kind: 'audio', enabled: true, stop: jest.fn() }
  const stream = {
    getTracks: () => [track],
    getAudioTracks: () => [track],
    getVideoTracks: () => [],
  } as unknown as MediaStream
  return {
    streamRef: { current: stream },
    ensureStream: jest.fn().mockResolvedValue(stream),
    stopStream: jest.fn(),
    startVideoRecording: jest.fn(),
    stopAndCollectVideoBlob: jest.fn().mockResolvedValue(null),
    setMicEnabled: jest.fn(),
    setCameraEnabled: jest.fn(),
    enableAllTracks: jest.fn(),
  } as unknown as InterviewMedia
}

const flush = () => act(async () => { await new Promise(resolve => setTimeout(resolve, 0)) })

/**
 * 時計だけ進め、タイマーは鳴らさない。面接のタイマーは毎回 Date.now から経過を計算するので、
 * 30分ぶん（1800回）鳴らさなくても結果は同じ。全部鳴らすと1件2秒かかり、負荷が高いと5秒の上限を超える。
 */
const skipClock = (ms: number) => jest.setSystemTime(Date.now() + ms)

type Route = (url: string, init?: RequestInit) => FakeResponse | Promise<FakeResponse | undefined> | undefined

describe('useInterviewSession の挙動', () => {
  const originalFetch = global.fetch
  let calls: string[]
  let turnBodies: FormData[]
  /** テストごとに差し替える応答。undefined を返すと既定の応答になる */
  let route: Route
  let setStatus: jest.Mock<void, [InterviewStatus]>

  beforeEach(() => {
    calls = []
    turnBodies = []
    route = () => undefined
    setStatus = jest.fn()
    window.sessionStorage.setItem('user_token', tokenExpiringIn(3600))
    window.localStorage.setItem('user_token', tokenExpiringIn(3600))
    Object.assign(globalThis, { MediaRecorder: FakeMediaRecorder, MediaStream: class {} })
    URL.createObjectURL = jest.fn(() => 'blob:fake')
    URL.revokeObjectURL = jest.fn()
    HTMLMediaElement.prototype.play = jest.fn().mockRejectedValue(new Error('jsdom: no audio'))
    HTMLMediaElement.prototype.load = jest.fn()
    jest.spyOn(console, 'error').mockImplementation(() => {})
    jest.spyOn(console, 'warn').mockImplementation(() => {})

    global.fetch = jest.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      calls.push(url)
      const custom = await route(url, init)
      if (custom) return custom
      if (url.includes('/api/auth/session')) return jsonResponse({ user_token: tokenExpiringIn(3600) })
      if (url.includes('/start-turn')) return turnResponse({ ai_text: '自己紹介をお願いします' })
      if (url.endsWith('/turn')) {
        turnBodies.push(init?.body as FormData)
        return turnResponse({ user_text: '回答', ai_text: '次の質問です' })
      }
      if (url.includes('/user/weight-scores')) return jsonResponse({ weight_scores: [] })
      if (url.includes('/interviews') && url.endsWith('/start')) return jsonResponse({ id: 1, status: 'in_progress' })
      if (url.endsWith('/interviews')) return jsonResponse({ id: 1, status: 'created' })
      return jsonResponse({})
    }) as unknown as typeof fetch
  })

  afterEach(() => {
    global.fetch = originalFetch
    window.sessionStorage.clear()
    window.localStorage.clear()
    jest.restoreAllMocks()
    delete (globalThis as { AudioContext?: unknown }).AudioContext
  })

  const renderSession = (media: InterviewMedia) =>
    renderHook(() => useInterviewSession({
      user,
      interviewCompany,
      companyQuestionHints: [],
      selectedPosition,
      media,
      status: 'connected',
      setStatus,
    }))

  const isDetail = (u: string) => /\/interviews\/1(\?|$)/.test(u)

  it('参加すると作成→開始→/start-turn の順に呼び、冒頭の質問を書き起こしに出す', async () => {
    const media = fakeMedia()
    const { result, unmount } = renderSession(media)

    await act(async () => { await result.current.handleJoin() })

    const order = calls.filter(u => !u.includes('/api/auth/session'))
    expect(order[0]).toMatch(/\/interviews$/)
    expect(order[1]).toMatch(/\/interviews\/1\/start$/)
    expect(order.some((u) => u.endsWith('/start-turn'))).toBe(true)
    expect(setStatus.mock.calls.map(c => c[0])).toEqual(['connecting', 'connected'])
    expect(result.current.session?.id).toBe(1)
    expect(result.current.utterances).toEqual([{ role: 'ai', text: '自己紹介をお願いします' }])
    expect(result.current.realtimeMode).toBe(false)
    expect(result.current.totalQuestionCount).toBe(3)
    expect(media.startVideoRecording).toHaveBeenCalledTimes(1)

    unmount()
  })

  it('Realtime 実験では Turn の割り込みを使わず、会話と音声停止の経路を保持する', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '回答' })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null as ((event: { streams: MediaStream[] }) => void) | null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const pause = jest.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
    const media = fakeMedia()
    const { result, unmount } = renderSession(media)
    try {
      await act(async () => { await result.current.handleJoin() })
      expect(result.current.realtimeMode).toBe(true)
      expect(calls.some(u => u.endsWith('/start-turn'))).toBe(false)
      expect(channel.send).toHaveBeenCalledWith(JSON.stringify({ type: 'response.create' }))

      act(() => { peer.ontrack?.({ streams: [media.streamRef.current!] }) })
      expect(result.current.aiSpeaking).toBe(true)
      expect(result.current.questionPlaying).toBe(false)
      act(() => receive({ type: 'response.done', response: { status: 'completed' } }))
      expect(result.current.aiSpeaking).toBe(false)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(true)
      expect(channel.send).toHaveBeenCalledWith(JSON.stringify({ type: 'input_audio_buffer.clear' }))
      act(() => { result.current.stopRecording() })
      await flush()
      expect(channel.send).toHaveBeenCalledWith(JSON.stringify({ type: 'input_audio_buffer.commit' }))
      expect(channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create')).toHaveLength(2)
      expect(calls.some(u => u.endsWith('/turn'))).toBe(false)

      await act(async () => { await result.current.handleStop() })
      expect(peer.close).toHaveBeenCalledTimes(1)
      expect(pause).toHaveBeenCalled()
      expect(result.current.aiSpeaking).toBe(false)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('出力上限で切れた面接官の発話は保存せず、再試行を出す', async () => {
    const savedRoles: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string }
        if (body.role) savedRoles.push(body.role)
        return jsonResponse({ text: '途中で切れた質問' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn(),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null as ((event: { streams: MediaStream[] }) => void) | null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const media = fakeMedia()
    const { result, unmount } = renderSession(media)
    try {
      await act(async () => { await result.current.handleJoin() })
      // response.created が無いと字幕は保存判定の前に無視されるので、実際の順で送る。
      act(() => receive({ type: 'response.created', response: { id: 'resp_cut' } }))
      act(() => receive({ type: 'response.output_audio_transcript.done', response_id: 'resp_cut', transcript: '途中で切れた質問' }))
      await flush()
      act(() => receive({
        type: 'response.done',
        response: { id: 'resp_cut', status: 'incomplete', status_details: { reason: 'max_output_tokens' } },
      }))
      await flush()
      expect(savedRoles).not.toContain('ai')
      expect(result.current.utterances.some((u) => u.role === 'ai')).toBe(false)
      expect(result.current.questionCutOff).toBe(true)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('session-info の取得に失敗したら、既定の Turn で始める', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ error: 'unavailable' }, false)
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    expect(setStatus).toHaveBeenCalledWith('connected')
    expect(setStatus).not.toHaveBeenCalledWith('error')
    expect(result.current.realtimeMode).toBe(false)
    expect(calls.some(u => u.endsWith('/start-turn'))).toBe(true)
    unmount()
  })

  it('Realtime の接続に失敗したら、接続済みのまま進めない', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ error: 'call failed' }, false)
      return undefined
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', {
      configurable: true,
      value: jest.fn(() => ({
        ontrack: null,
        iceGatheringState: 'complete',
        localDescription: { sdp: 'test-offer' },
        addTrack: jest.fn(),
        createDataChannel: () => ({ readyState: 'open', addEventListener: jest.fn(), send: jest.fn(), close: jest.fn() }),
        createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
        setLocalDescription: async () => {},
        setRemoteDescription: async () => {},
        close: jest.fn(),
      })),
    })
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      expect(setStatus).toHaveBeenLastCalledWith('error')
      expect(result.current.errorMessage).toBeTruthy()
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('指示文の更新に失敗したら、前の指示のまま次の質問を始めない', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ error: 'save failed' }, false)
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        if (JSON.parse(body).type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '回答' })
        }
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null as ((event: { streams: MediaStream[] }) => void) | null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const media = fakeMedia()
    const { result, unmount } = renderSession(media)
    try {
      await act(async () => { await result.current.handleJoin() })
      const createsBefore = channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create').length
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      const createsAfter = channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create').length
      expect(createsAfter).toBe(createsBefore)
      expect(result.current.errorMessage).toBe('次の質問の準備ができませんでした。もう一度お試しください。')
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('指示文の更新が終わるまで、次の質問を始めない', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        if (JSON.parse(body).type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '回答' })
        }
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      const createsBefore = channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create').length
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'session.update')).toBe(true)
      expect(channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create')).toHaveLength(createsBefore)
      act(() => receive({ type: 'session.updated' }))
      await flush()
      expect(channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create')).toHaveLength(createsBefore + 1)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('再試行のあと、前の質問の字幕を新しい質問として保存しない', async () => {
    const savedAi: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; text?: string }
        if (body.role === 'ai' && body.text) savedAi.push(body.text)
        return jsonResponse({ text: body.text || '', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn(),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({
        type: 'response.done',
        response: { id: 'resp_1', status: 'incomplete', status_details: { reason: 'max_output_tokens' } },
      }))
      await act(async () => { result.current.retryRealtimeQuestion() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => receive({ type: 'response.output_audio_transcript.done', response_id: 'resp_2', transcript: '自己紹介をお願いします。' }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      act(() => receive({ type: 'response.output_audio_transcript.done', response_id: 'resp_1', transcript: '途中で切れた質問' }))
      await flush()
      expect(savedAi).toEqual(['自己紹介をお願いします。'])
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('指示文の更新に失敗したあとは、答え直さず同じ指示で再試行する', async () => {
    let userSaves = 0
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string }
        if (body.role === 'user') userSaves += 1
        return jsonResponse({ text: '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let failUpdate = false
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '回答' })
        }
        if (sent.type === 'session.update') {
          receive(failUpdate ? { type: 'error' } : { type: 'session.updated' })
        }
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      failUpdate = true
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      expect(userSaves).toBe(1)
      const updatesBefore = channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'session.update').length
      failUpdate = false
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      const updates = channel.send.mock.calls
        .map((call) => JSON.parse(String(call[0])) as { type?: string; session?: { instructions?: string } })
        .filter((event) => event.type === 'session.update')
      expect(updates).toHaveLength(updatesBefore + 1)
      expect(updates.at(-1)?.session?.instructions).toBe('次の指示')
      expect(userSaves).toBe(1)
      expect(channel.send.mock.calls.filter((call) => JSON.parse(String(call[0])).type === 'response.create').length).toBeGreaterThan(1)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('再試行の送信に失敗したら、途中で切れた質問へ答えさせない', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let failCreate = false
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        if (failCreate && JSON.parse(body).type === 'response.create') throw new Error('send failed')
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({
        type: 'response.done',
        response: { status: 'incomplete', status_details: { reason: 'max_output_tokens' } },
      }))
      failCreate = true
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'input_audio_buffer.clear')).toBe(false)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('回答の保存だけ失敗したら、同じ保存を送り直すまで答え直させない', async () => {
    const userSaveIds: string[] = []
    let failUserSave = true
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; client_utterance_id?: string }
        if (body.role === 'user') {
          userSaveIds.push(body.client_utterance_id || '')
          if (failUserSave) return jsonResponse({ error: 'timeout' }, false)
        }
        return jsonResponse({ text: '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      expect(userSaveIds).toHaveLength(1)
      failUserSave = false
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      expect(userSaveIds).toHaveLength(2)
      expect(userSaveIds[1]).toBe(userSaveIds[0])
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'session.update')).toBe(true)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('保存が4秒を超えても、終わるまで答え直させない', async () => {
    let releaseSave: (() => void) | undefined
    const saveGate = new Promise<void>((resolve) => { releaseSave = resolve })
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string }
        if (body.role === 'user') {
          return saveGate.then(() => jsonResponse({ text: '自己紹介です', instructions: '次の指示' }))
        }
        return jsonResponse({ text: '質問', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 4500)) })
      expect(result.current.turnPending).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      releaseSave?.()
      await flush()
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'session.update')).toBe(true)
    } finally {
      releaseSave?.()
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('書き起こしが4秒より遅れても、届くまで答え直させず保存する', async () => {
    let userSaves = 0
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string }
        if (body.role === 'user') userSaves += 1
        return jsonResponse({ text: '自己紹介です', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 4500)) })
      expect(result.current.turnPending).toBe(true)
      expect(userSaves).toBe(0)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' }))
      await flush()
      expect(userSaves).toBe(1)
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'session.update')).toBe(true)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  }, 10000)

  it('保存が終わった次の質問では、もう一度答えられる', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '自己紹介です', instructions: '次の指示' })
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      act(() => receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(true)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('打ち切ったあとに答え直しても、前の書き起こしでは計画を進めない', async () => {
    const userTexts: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; text?: string }
        if (body.role === 'user') userTexts.push(body.text || '')
        return jsonResponse({ text: body.text || '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let commits = 0
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          commits += 1
          receive({ type: 'input_audio_buffer.committed', item_id: `item_${commits}` })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 15500)) })
      expect(result.current.questionCutOff).toBe(true)
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      act(() => receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(true)
      act(() => { result.current.stopRecording() })
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_1', transcript: '古い自己紹介' }))
      await flush()
      expect(userTexts).toEqual([])
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_2', transcript: '答え直した自己紹介' }))
      await flush()
      expect(userTexts).toEqual(['答え直した自己紹介'])
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  }, 20000)

  it('committed が遅れた打ち切りのあとでも、答え直しの書き起こしを保存する', async () => {
    const userTexts: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; text?: string }
        if (body.role === 'user') userTexts.push(body.text || '')
        return jsonResponse({ text: body.text || '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 15500)) })
      expect(result.current.questionCutOff).toBe(true)
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      act(() => receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_2', transcript: '答え直した自己紹介' }))
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_1', transcript: '古い自己紹介' }))
      act(() => receive({ type: 'input_audio_buffer.committed', item_id: 'item_1' }))
      act(() => receive({ type: 'input_audio_buffer.committed', item_id: 'item_2' }))
      await flush()
      expect(userTexts).toEqual(['答え直した自己紹介'])
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  }, 20000)

  it('commit が失敗したあと答え直しても、次の書き起こしを保存する', async () => {
    const userTexts: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; text?: string }
        if (body.role === 'user') userTexts.push(body.text || '')
        return jsonResponse({ text: body.text || '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let commits = 0
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          commits += 1
          if (commits === 1) receive({ type: 'error', error: { code: 'input_audio_buffer_commit_empty' } })
          else {
            receive({ type: 'input_audio_buffer.committed', item_id: 'item_2' })
            receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_2', transcript: '答え直した自己紹介' })
          }
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 15500)) })
      expect(result.current.questionCutOff).toBe(true)
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      act(() => receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      expect(userTexts).toEqual(['答え直した自己紹介'])
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  }, 20000)

  /** Realtime の DataChannel と PeerConnection の偽物。onSend で送信イベントへの応答を決める。 */
  const fakeRealtime = (onSend: (sent: { type?: string }, receive: (event: Record<string, unknown>) => void) => void) => {
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => onSend(JSON.parse(body) as { type?: string }, receive)),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const restore = () => {
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
    return { receive, channel, restore }
  }

  it('打ち切り後に遅れて届いた commit の error で、再試行した質問と次の回答を止めない', async () => {
    const userTexts: string[] = []
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; text?: string }
        if (body.role === 'user') userTexts.push(body.text || '')
        return jsonResponse({ text: body.text || '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let commits = 0
    const rt = fakeRealtime((sent, receive) => {
      if (sent.type === 'session.update') receive({ type: 'session.updated' })
      if (sent.type === 'input_audio_buffer.commit') {
        commits += 1
        // 1回目は応答なし（遅れて error が来る）。2回目は正常に届く。
        if (commits === 2) {
          receive({ type: 'input_audio_buffer.committed', item_id: 'item_2' })
          receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_2', transcript: '答え直した自己紹介' })
        }
      }
    })
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => rt.receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => rt.receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 15500)) })
      expect(result.current.questionCutOff).toBe(true)
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      act(() => rt.receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => rt.receive({ type: 'error', error: { code: 'input_audio_buffer_commit_empty' } }))
      act(() => rt.receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      expect(result.current.questionCutOff).toBe(false)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(true)
      act(() => { result.current.stopRecording() })
      await flush()
      expect(userTexts).toEqual(['答え直した自己紹介'])
    } finally {
      unmount()
      rt.restore()
    }
  }, 20000)

  it('正常に完了した質問には、途中で届いた error のあとでも答えられる', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      return undefined
    }
    const rt = fakeRealtime((sent, receive) => {
      if (sent.type === 'session.update') receive({ type: 'session.updated' })
    })
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => rt.receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => rt.receive({ type: 'error', error: { code: 'unknown' } }))
      act(() => rt.receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      expect(result.current.questionCutOff).toBe(false)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(true)
    } finally {
      unmount()
      rt.restore()
    }
  })

  it('指示文の更新に失敗したあと再試行が通ったら、準備失敗の文を消す', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let updates = 0
    const rt = fakeRealtime((sent, receive) => {
      if (sent.type === 'session.update') {
        updates += 1
        receive(updates === 1 ? { type: 'error', error: { code: 'session_update_failed' } } : { type: 'session.updated' })
      }
      if (sent.type === 'input_audio_buffer.commit') {
        receive({ type: 'input_audio_buffer.committed', item_id: 'item_1' })
        receive({ type: 'conversation.item.input_audio_transcription.completed', item_id: 'item_1', transcript: '自己紹介です' })
      }
    })
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => rt.receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => rt.receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      await flush()
      expect(result.current.errorMessage).toBe('次の質問の準備ができませんでした。もう一度お試しください。')
      await act(async () => { result.current.retryRealtimeQuestion() })
      await flush()
      act(() => rt.receive({ type: 'response.created', response: { id: 'resp_2' } }))
      act(() => rt.receive({ type: 'response.done', response: { id: 'resp_2', status: 'completed' } }))
      expect(result.current.questionCutOff).toBe(false)
      expect(result.current.errorMessage).toBeNull()
    } finally {
      unmount()
      rt.restore()
    }
  })

  it('書き起こしが届かないまま打ち切ったら、遅れて届いても保存しない', async () => {
    let userSaves = 0
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string }
        if (body.role === 'user') userSaves += 1
        return jsonResponse({ text: '自己紹介です', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 15500)) })
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      act(() => receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' }))
      await flush()
      expect(userSaves).toBe(0)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  }, 20000)

  it('再試行中にもう一度押しても、同じ保存を並走させない', async () => {
    const userSaveIds: string[] = []
    let releaseRetry: (() => void) | undefined
    const retryGate = new Promise<void>((resolve) => { releaseRetry = resolve })
    let userSaves = 0
    route = (url, init) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) {
        const body = JSON.parse(String(init?.body)) as { role?: string; client_utterance_id?: string }
        if (body.role === 'user') {
          userSaves += 1
          userSaveIds.push(body.client_utterance_id || '')
          if (userSaves === 1) return jsonResponse({ error: 'timeout' }, false)
          return retryGate.then(() => jsonResponse({ text: '回答', instructions: '次の指示' }))
        }
        return jsonResponse({ text: '回答', instructions: '次の指示' })
      }
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn((body: string) => {
        const sent = JSON.parse(body) as { type?: string }
        if (sent.type === 'input_audio_buffer.commit') {
          receive({ type: 'conversation.item.input_audio_transcription.completed', transcript: '自己紹介です' })
        }
        if (sent.type === 'session.update') receive({ type: 'session.updated' })
      }),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'response.created', response: { id: 'resp_1' } }))
      act(() => receive({ type: 'response.done', response: { id: 'resp_1', status: 'completed' } }))
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
      await flush()
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.retryRealtimeQuestion() })
      act(() => { result.current.retryRealtimeQuestion() })
      await flush()
      expect(userSaveIds).toHaveLength(2)
      releaseRetry?.()
      await flush()
    } finally {
      releaseRetry?.()
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('質問の開始後に error が来たら、答えさせず再試行を出す', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn(),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({ type: 'error' }))
      expect(result.current.questionCutOff).toBe(true)
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  it('質問が途中で切れている間は、回答を始めない', async () => {
    route = (url) => {
      if (url.endsWith('/realtime/session-info')) return jsonResponse({ realtime_experiment: true })
      if (url.endsWith('/realtime/call')) return jsonResponse({ sdp: 'test-answer' })
      if (url.endsWith('/realtime-utterance')) return jsonResponse({ text: '回答', instructions: '次の指示' })
      return undefined
    }
    let onMessage: ((message: { data: string }) => void) | undefined
    const receive = (event: Record<string, unknown>) => onMessage?.({ data: JSON.stringify(event) })
    const channel = {
      readyState: 'open',
      addEventListener: (type: string, listener: (message: { data: string }) => void) => {
        if (type === 'message') onMessage = listener
      },
      send: jest.fn(),
      close: jest.fn(),
    }
    const peer = {
      ontrack: null,
      iceGatheringState: 'complete',
      localDescription: { sdp: 'test-offer' },
      addTrack: jest.fn(),
      createDataChannel: () => channel,
      createOffer: async () => ({ type: 'offer', sdp: 'test-offer' }),
      setLocalDescription: async () => {},
      setRemoteDescription: async () => {},
      close: jest.fn(),
    }
    const originalPeer = Object.getOwnPropertyDescriptor(globalThis, 'RTCPeerConnection')
    Object.defineProperty(globalThis, 'RTCPeerConnection', { configurable: true, value: jest.fn(() => peer) })
    HTMLMediaElement.prototype.play = jest.fn().mockResolvedValue(undefined)
    const { result, unmount } = renderSession(fakeMedia())
    try {
      await act(async () => { await result.current.handleJoin() })
      act(() => receive({
        type: 'response.done',
        response: { status: 'incomplete', status_details: { reason: 'max_output_tokens' } },
      }))
      act(() => { result.current.startRecording() })
      expect(result.current.isRecording).toBe(false)
      expect(channel.send.mock.calls.some((call) => JSON.parse(String(call[0])).type === 'input_audio_buffer.clear')).toBe(false)
    } finally {
      unmount()
      if (originalPeer) Object.defineProperty(globalThis, 'RTCPeerConnection', originalPeer)
      else Reflect.deleteProperty(globalThis, 'RTCPeerConnection')
    }
  })

  // SOCAIAGENT-853: 選んだ面接の段階を /start-turn と /turn の両方に渡す。未選択なら空（従来どおり）。
  it.each([
    ['second', 'second'],
    [undefined, ''],
  ] as const)('面接の段階 %s を /start-turn・/turn に渡す', async (interviewStage, want) => {
    const startBodies: string[] = []
    route = (url, init) => {
      if (url.includes('/start-turn')) startBodies.push(String(init?.body))
      return undefined
    }
    const { result, unmount } = renderHook(() => useInterviewSession({
      user,
      interviewCompany,
      companyQuestionHints: [],
      selectedPosition,
      interviewStage,
      media: fakeMedia(),
      status: 'connected',
      setStatus,
    }))
    await act(async () => { await result.current.handleJoin() })
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(JSON.parse(startBodies[0]).stage).toBe(want)
    expect(turnBodies[0].get('stage')).toBe(want)
    unmount()
  })

  // #2274: 履歴書の参照は /start-turn（JSON の boolean）と /turn（フォームの "true"）の両方に渡す。未指定は false。
  it.each([
    [true, true, 'true'],
    [undefined, false, 'false'],
  ] as const)('履歴書の参照 %s を /start-turn・/turn に渡す', async (resumeReference, wantJson, wantForm) => {
    const startBodies: string[] = []
    route = (url, init) => {
      if (url.includes('/start-turn')) startBodies.push(String(init?.body))
      return undefined
    }
    const { result, unmount } = renderHook(() => useInterviewSession({
      user,
      interviewCompany,
      companyQuestionHints: [],
      selectedPosition,
      resumeReference,
      media: fakeMedia(),
      status: 'connected',
      setStatus,
    }))
    await act(async () => { await result.current.handleJoin() })
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(JSON.parse(startBodies[0]).resume_reference).toBe(wantJson)
    expect(turnBodies[0].get('resume_reference')).toBe(wantForm)
    unmount()
  })

  it('準備画面でマイク・カメラをオフにして参加すると、実トラックも表示もオンに戻る（SOCAIAGENT-1059）', async () => {
    const audio = { kind: 'audio', enabled: true, readyState: 'live', stop: jest.fn() }
    const video = { kind: 'video', enabled: true, readyState: 'live', stop: jest.fn() }
    const stream = {
      getTracks: () => [audio, video],
      getAudioTracks: () => [audio],
      getVideoTracks: () => [video],
    } as unknown as MediaStream
    const getUserMedia = jest.fn().mockResolvedValue(stream)
    Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia }, configurable: true })
    const { result, unmount } = renderHook(() => {
      const media = useInterviewMedia({ loading: false, status: 'lobby' })
      const session = useInterviewSession({
        user, interviewCompany, companyQuestionHints: [], selectedPosition, media, status: 'lobby', setStatus,
      })
      return { media, session }
    })
    await flush()
    act(() => { result.current.media.toggleMic() })
    act(() => { result.current.media.toggleCamera() })
    expect(audio.enabled).toBe(false)
    expect(video.enabled).toBe(false)
    expect(result.current.media.micEnabled).toBe(false)

    await act(async () => { await result.current.session.handleJoin() })

    expect(audio.enabled).toBe(true)
    expect(video.enabled).toBe(true)
    expect(result.current.media.micEnabled).toBe(true)
    expect(result.current.media.cameraEnabled).toBe(true)
    // 追加のデバイス取得はしない
    expect(getUserMedia).toHaveBeenCalledTimes(1)

    // 面接中のカメラボタンも表示と実トラックが一致する
    act(() => { result.current.media.toggleCamera() })
    expect(result.current.media.cameraEnabled).toBe(false)
    expect(video.enabled).toBe(false)

    unmount()
  })

  it('セッション作成の応答前に終了したら、選択画面に戻ったまま留まり、作成されたセッションだけを閉じる（SOCAIAGENT-1060）', async () => {
    const create = deferred<FakeResponse>()
    route = (url) => (url.endsWith('/interviews') ? create.promise : undefined)
    const { result, unmount } = renderSession(fakeMedia())

    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    expect(setStatus).toHaveBeenLastCalledWith('selection')

    await act(async () => { create.resolve(jsonResponse({ id: 5, status: 'created' })); await join })
    await flush()

    expect(setStatus).toHaveBeenLastCalledWith('selection')
    expect(setStatus).not.toHaveBeenCalledWith('connected')
    expect(calls.some(u => u.endsWith('/interviews/5/start'))).toBe(false)
    expect(calls.some(u => u.endsWith('/start-turn'))).toBe(false)
    expect(calls.filter(u => u.endsWith('/interviews/5/finish'))).toHaveLength(1)
    expect(result.current.session).toBeNull()

    unmount()
  })

  it('開始の後・最初の質問の前に終了したら、面接画面へ戻さず通常の終了処理を行う（SOCAIAGENT-1060）', async () => {
    const info = deferred<FakeResponse>()
    route = (url) => (url.endsWith('/realtime/session-info') ? info.promise : undefined)
    const { result, unmount } = renderSession(fakeMedia())

    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await flush()
    expect(calls.some(u => u.endsWith('/interviews/1/start'))).toBe(true)
    await act(async () => { await result.current.handleStop() })
    await act(async () => { info.resolve(jsonResponse({ realtime_experiment: false })); await join })
    await flush()

    expect(setStatus).toHaveBeenLastCalledWith('finished')
    expect(setStatus).not.toHaveBeenCalledWith('connected')
    expect(calls.some(u => u.endsWith('/start-turn'))).toBe(false)
    expect(calls.some(u => u.endsWith('/interviews/1/finish'))).toBe(true)

    unmount()
  })

  it('2回目の接続中に終了しても、1回目のセッションでレポート取得・終了APIを呼ばない（SOCAIAGENT-1060）', async () => {
    route = (url) => (isDetail(url) ? jsonResponse({ session: { id: 1 }, report: { id: 9 } }) : undefined)
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(result.current.reportStatus).toBe('ready')

    const create = deferred<FakeResponse>()
    route = (url) => (url.endsWith('/interviews') ? create.promise : undefined)
    const before = calls.length
    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { create.resolve(jsonResponse({ id: 2, status: 'created' })); await join })
    await flush()

    const after = calls.slice(before)
    expect(after.some(u => /\/interviews\/1(\/|\?|$)/.test(u))).toBe(false)
    expect(after.filter(u => u.endsWith('/interviews/2/finish'))).toHaveLength(1)
    expect(result.current.report).toBeNull()
    // セッションが無いので、レポート待ち(止まったままの進捗カード)にせず選択画面へ戻す
    expect(result.current.reportStatus).toBe('idle')
    expect(setStatus).toHaveBeenLastCalledWith('selection')

    unmount()
  })

  it('中止した参加処理が後から失敗しても、error に書き換えない（SOCAIAGENT-1060）', async () => {
    let rejectCreate: (e: Error) => void = () => {}
    route = (url) => (url.endsWith('/interviews')
      ? new Promise<FakeResponse>((_, reject) => { rejectCreate = reject })
      : undefined)
    const media = fakeMedia()
    const { result, unmount } = renderSession(media)

    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    const stopCalls = (media.stopStream as jest.Mock).mock.calls.length
    await act(async () => { rejectCreate(new Error('network')); await join })

    expect(setStatus).not.toHaveBeenCalledWith('error')
    expect(setStatus).toHaveBeenLastCalledWith('selection')
    expect(result.current.errorMessage).not.toBe('network')
    expect((media.stopStream as jest.Mock).mock.calls.length).toBe(stopCalls)

    unmount()
  })

  const keepaliveFinishes = (inits: Array<{ url: string; init?: RequestInit }>) =>
    inits.filter(c => c.url.endsWith('/finish') && c.init?.keepalive === true)

  it('開始の応答待ち中にページを離れる（アンマウント）と、作成済みセッションを keepalive で終了する（SOCAIAGENT-1060）', async () => {
    const inits: Array<{ url: string; init?: RequestInit }> = []
    const start = deferred<FakeResponse>()
    route = (url, init) => {
      inits.push({ url, init })
      return url.endsWith('/interviews/1/start') ? start.promise : undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await flush()

    unmount()
    await act(async () => { start.resolve(jsonResponse({ id: 1, status: 'in_progress' })); await join })
    await flush()

    expect(keepaliveFinishes(inits)).toHaveLength(1)
    expect(calls.some(u => u.endsWith('/start-turn'))).toBe(false)
  })

  it('作成直後に中止したセッションの終了が通信エラーでも、短く再試行する（SOCAIAGENT-1060）', async () => {
    const create = deferred<FakeResponse>()
    let finishTries = 0
    route = (url) => {
      if (url.endsWith('/interviews')) return create.promise
      if (url.endsWith('/interviews/5/finish') && ++finishTries === 1) throw new Error('network')
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    let join: Promise<void> = Promise.resolve()
    await act(async () => { join = result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { create.resolve(jsonResponse({ id: 5, status: 'created' })); await join })
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 1500)) })

    expect(finishTries).toBeGreaterThanOrEqual(2)
    unmount()
  })

  it('面接中にページを離れると、終了APIを keepalive で1回だけ送る（SOCAIAGENT-1061）', async () => {
    const inits: Array<{ url: string; init?: RequestInit }> = []
    route = (url, init) => { inits.push({ url, init }); return undefined }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    act(() => { window.dispatchEvent(new Event('pagehide')) })
    act(() => { window.dispatchEvent(new Event('pagehide')) })

    const sent = keepaliveFinishes(inits)
    expect(sent).toHaveLength(1)
    expect(sent[0].url).toBe('/api/bff/interviews/1/finish')
    expect(sent[0].init?.method).toBe('POST')
    // 認証は Cookie を middleware が X-User-Token に載せ替える。同一オリジンで Cookie を送る
    expect(sent[0].init?.credentials).toBe('same-origin')
    expect(JSON.parse(String(sent[0].init?.body))).toEqual({ user_id: 7 })

    unmount()
  })

  it('bfcache に入るだけ(persisted=true)なら終了を送らず、破棄される(persisted=false)ときだけ送る（SOCAIAGENT-1061）', async () => {
    const inits: Array<{ url: string; init?: RequestInit }> = []
    route = (url, init) => { inits.push({ url, init }); return undefined }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    act(() => { window.dispatchEvent(Object.assign(new Event('pagehide'), { persisted: true })) })
    expect(keepaliveFinishes(inits)).toHaveLength(0)

    act(() => { window.dispatchEvent(Object.assign(new Event('pagehide'), { persisted: false })) })
    expect(keepaliveFinishes(inits)).toHaveLength(1)

    unmount()
  })

  it('終了処理中にページを離れても、keepalive の終了は送らない（SOCAIAGENT-1061）', async () => {
    const inits: Array<{ url: string; init?: RequestInit }> = []
    route = (url, init) => { inits.push({ url, init }); return undefined }
    const media = fakeMedia()
    let releaseVideo: (b: Blob | null) => void = () => {}
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockImplementation(() => new Promise((r) => { releaseVideo = r }))
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })

    let stop: Promise<void> = Promise.resolve()
    await act(async () => { stop = result.current.handleStop() })
    act(() => { window.dispatchEvent(new Event('pagehide')) })
    await act(async () => { releaseVideo(null); await stop })

    expect(keepaliveFinishes(inits)).toHaveLength(0)
    expect(calls.filter(u => u.endsWith('/interviews/1/finish'))).toHaveLength(1)

    unmount()
  })

  it('「再接続する」は元のセッションを終了してから新しいセッションを作る（SOCAIAGENT-1061）', async () => {
    let startCount = 0
    route = (url) => {
      if (url.endsWith('/interviews/1/start')) {
        startCount += 1
        if (startCount === 1) return jsonResponse({ error: 'x' }, false)
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    expect(setStatus).toHaveBeenLastCalledWith('error')

    const before = calls.length
    await act(async () => { await result.current.handleReconnect() })

    const after = calls.slice(before).filter(u => !u.includes('/api/auth/session'))
    const finishIdx = after.findIndex(u => u.endsWith('/interviews/1/finish'))
    const createIdx = after.findIndex(u => /\/interviews$/.test(u))
    expect(finishIdx).toBeGreaterThan(-1)
    expect(finishIdx).toBeLessThan(createIdx)
    expect(setStatus).toHaveBeenLastCalledWith('connected')

    unmount()
  })

  it('再接続で元のセッションの終了が失敗しても、新しいセッションは作る（SOCAIAGENT-1061）', async () => {
    let failStart = true
    route = (url) => {
      if (url.endsWith('/interviews/1/start') && failStart) { failStart = false; return jsonResponse({ error: 'x' }, false) }
      if (url.endsWith('/interviews/1/finish')) return jsonResponse({ error: 'x' }, false)
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    const before = calls.length

    await act(async () => { await result.current.handleReconnect() })

    expect(calls.slice(before).some(u => /\/interviews$/.test(u))).toBe(true)
    expect(setStatus).toHaveBeenLastCalledWith('connected')

    unmount()
  })

  it('エラー画面で回答0件のまま終了したら、終了APIは呼ぶがレポートは待たず、作られない旨を出す（SOCAIAGENT-1061）', async () => {
    route = (url) => (url.endsWith('/interviews/1/start') ? jsonResponse({ error: 'x' }, false) : undefined)
    const fakeMediaStable = fakeMedia()
    const { result, rerender, unmount } = renderHook(
      ({ status }: { status: InterviewStatus }) => useInterviewSession({
        user, interviewCompany, companyQuestionHints: [], selectedPosition, media: fakeMediaStable, status, setStatus,
      }),
      { initialProps: { status: 'connecting' as InterviewStatus } },
    )
    await act(async () => { await result.current.handleJoin() })
    rerender({ status: 'error' })

    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(calls.some(u => u.endsWith('/interviews/1/finish'))).toBe(true)
    expect(calls.some(isDetail)).toBe(false)
    expect(result.current.reportStatus).toBe('idle')
    expect(result.current.errorMessage).toBe(NO_ANSWER_REPORT_MESSAGE)
    expect(setStatus).toHaveBeenLastCalledWith('finished')

    unmount()
  })

  it('参加に失敗したら error にしてメッセージを出し、メディアを止める', async () => {
    const media = fakeMedia()
    ;(media.ensureStream as jest.Mock).mockRejectedValue(new Error('NotAllowedError'))
    const { result, unmount } = renderSession(media)

    await act(async () => { await result.current.handleJoin() })

    expect(setStatus.mock.calls.map(c => c[0])).toEqual(['connecting', 'error'])
    expect(result.current.errorMessage).toContain('アクセスが拒否されました')
    expect(media.stopStream).toHaveBeenCalled()
    expect(calls.some(u => u.endsWith('/interviews'))).toBe(false)

    unmount()
  })

  it('同意前は参加せずに同意ダイアログを開く', async () => {
    const { result, unmount } = renderSession(fakeMedia())

    act(() => { result.current.handleJoinWithConsent() })
    await flush()

    expect(result.current.consentDialogOpen).toBe(true)
    expect(calls).toHaveLength(0)

    unmount()
  })

  it('ターンの応答で質問番号・総数・深掘り・カテゴリ・書き起こしを更新し、送信内容に反映する', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({
        user_text: '1つ目の回答',
        ai_text: '2問目です',
        question_source: 'bank',
        total_questions: 5,
        is_deepening: true,
        question_category: 'motivation',
      })
    }
    act(() => { result.current.startRecording() })
    expect(result.current.isRecording).toBe(true)
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(result.current.currentQuestionIndex).toBe(2)
    expect(result.current.totalQuestionCount).toBe(5)
    expect(result.current.isDeepeningQuestion).toBe(true)
    expect(result.current.questionCategory).toBe('motivation')
    expect(result.current.turnPending).toBe(false)
    expect(result.current.isRecording).toBe(false)
    expect(result.current.utterances).toEqual([
      { role: 'ai', text: '自己紹介をお願いします' },
      { role: 'user', text: '1つ目の回答' },
      { role: 'ai', text: '2問目です' },
    ])
    const first = turnBodies[0]
    expect(first.get('turn_count')).toBe('1')
    expect(first.get('question_index')).toBe('1')
    expect(first.get('total_questions')).toBe('3')
    expect(first.get('company_name')).toBe('テスト株式会社')
    expect(first.get('question_duration_seconds')).toBe('180')
    expect((first.get('audio') as File).name).toBe('audio.webm')

    // 2ターン目は更新後の値で送る
    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: '2つ目の回答', ai_text: '3問目です' })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()
    const second = turnBodies[1]
    expect(second.get('turn_count')).toBe('2')
    expect(second.get('question_index')).toBe('2')
    expect(second.get('total_questions')).toBe('5')
    expect(result.current.isDeepeningQuestion).toBe(false)
    expect(result.current.questionCategory).toBeNull()

    unmount()
  })

  it('ターンが失敗したらエラーを出し、応答待ちを解く', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    route = (url) => (url.endsWith('/turn') ? jsonResponse({ error: '処理に失敗しました' }, false) : undefined)
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    expect(result.current.turnPending).toBe(true)
    await flush()
    await flush()

    expect(result.current.turnPending).toBe(false)
    expect(result.current.errorMessage).toBeTruthy()
    expect(result.current.turnFailed).toBe(true)

    route = (url) => (url.endsWith('/turn') ? turnResponse({ user_text: 'もう一度', ai_text: '次です' }) : undefined)
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()
    expect(result.current.turnFailed).toBe(false)
    // 接続中はエラー文も帯に出るので、送り直しが通ったら前回の失敗文を残さない。
    expect(result.current.errorMessage).toBeNull()

    unmount()
  })

  it('入り直すと、前回の送信失敗は消える', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    route = (url) => (url.endsWith('/turn') ? jsonResponse({ error: '処理に失敗しました' }, false) : undefined)
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()
    expect(result.current.turnFailed).toBe(true)

    await act(async () => { await result.current.handleJoin() })
    expect(result.current.turnFailed).toBe(false)
    unmount()
  })

  /** /turn は /start-turn の完了を待ってから飛ぶ。fetch が始まるまで待たないと、拒否も解決も届かない。 */
  const waitForTurnFetch = async () => {
    for (let i = 0; i < 10 && !calls.some((url) => url.endsWith('/turn')); i++) await flush()
    expect(calls.some((url) => url.endsWith('/turn'))).toBe(true)
  }

  it('古いターンの失敗は、入り直したあとの警告を書き換えない', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    let rejectTurn: (reason: unknown) => void = () => {}
    route = (url) => {
      if (!url.endsWith('/turn')) return undefined
      return new Promise<FakeResponse>((_, reject) => { rejectTurn = reject })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await waitForTurnFetch()

    route = () => undefined
    await act(async () => { await result.current.handleJoin() })
    expect(result.current.turnFailed).toBe(false)
    await act(async () => { rejectTurn(new Error('遅れた失敗')) })
    await flush()
    expect(result.current.turnFailed).toBe(false)
    unmount()
  })

  it('古いターンの成功は、入り直したあとの警告を消さない', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    let resolveTurn: (value: FakeResponse) => void = () => {}
    route = (url) => {
      if (!url.endsWith('/turn')) return undefined
      return new Promise<FakeResponse>((resolve) => { resolveTurn = resolve })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await waitForTurnFetch()

    route = () => undefined
    await act(async () => { await result.current.handleJoin() })
    route = (url) => (url.endsWith('/turn') ? jsonResponse({ error: '処理に失敗しました' }, false) : undefined)
    await act(async () => { await result.current.sendTurnText('次の回答') })
    await flush()
    await flush()
    expect(result.current.turnFailed).toBe(true)

    await act(async () => { resolveTurn(turnResponse({ user_text: '古い回答', ai_text: '遅れた成功' })) })
    await flush()
    expect(result.current.turnFailed).toBe(true)
    unmount()
  })

  it('空音声のあと音声が復旧したらバナーは消え、文字回答欄は残る（#1831）', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: '回答', ai_text: '次へ' }, { emptyAudio: true })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(result.current.textContinueMode).toBe(true)
    expect(result.current.voiceDegradeText).toMatch(/再生できません/)

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: '2つ目', ai_text: '続けます' })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(result.current.textContinueMode).toBe(true)
    expect(result.current.voiceDegradeText).toBeNull()

    unmount()
  })

  it('stt_failed が連続2回で文字回答に入り、1回ではハンズフリーを止めない（#1831）', async () => {
    class FakeAudioContext {
      state = 'running'
      createMediaStreamSource() {
        return { connect: jest.fn(), disconnect: jest.fn() }
      }
      createAnalyser() {
        return {
          fftSize: 0,
          frequencyBinCount: 32,
          getFloatTimeDomainData: (buf: Float32Array) => { buf.fill(0) },
          connect: jest.fn(),
        }
      }
      close() {
        return Promise.resolve()
      }
    }
    Object.assign(globalThis, { AudioContext: FakeAudioContext })

    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    act(() => { result.current.setHandsFreeMode(true) })

    const sttFailedTurn = () => {
      route = (url, init) => {
        if (!url.endsWith('/turn')) return undefined
        turnBodies.push(init?.body as FormData)
        return turnResponse({
          user_text: '（聞き取れませんでした）',
          ai_text: 'もう一度お願いします',
          stt_failed: true,
        })
      }
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
    }

    sttFailedTurn()
    await flush()
    await flush()
    expect(result.current.textContinueMode).toBe(false)
    expect(result.current.handsFreeMode).toBe(true)
    expect(result.current.voiceDegradeText).toMatch(/聞き取れません/)

    sttFailedTurn()
    await flush()
    await flush()
    expect(result.current.textContinueMode).toBe(true)
    expect(result.current.handsFreeMode).toBe(false)

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: 'チームで開発しました', ai_text: '具体的には？' })
    }
    await act(async () => { await result.current.sendTurnText('チームで開発しました') })
    await flush()

    const textTurn = turnBodies[2]
    expect(textTurn.get('answer_text')).toBe('チームで開発しました')
    expect(textTurn.get('audio')).toBeNull()
    expect(result.current.voiceDegradeText).toBeNull()
    expect(result.current.textContinueMode).toBe(true)

    unmount()
  })

  it('文字回答に入ったあとトグルを ON に戻すと VAD が有効になる（#1831）', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: '', ai_text: '音声がありません' }, { emptyAudio: true })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()
    expect(result.current.textContinueMode).toBe(true)
    expect(result.current.handsFreeMode).toBe(false)
    expect(vadEnabled()).toBe(false)

    act(() => { result.current.setHandsFreeMode(true) })
    expect(result.current.handsFreeMode).toBe(true)
    expect(vadEnabled()).toBe(true)

    unmount()
  })

  it('stt_failed のあいだに成功を挟むと連続回数を数え直す（#1831）', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    act(() => { result.current.setHandsFreeMode(true) })

    const send = (sttFailed: boolean) => {
      route = (url, init) => {
        if (!url.endsWith('/turn')) return undefined
        turnBodies.push(init?.body as FormData)
        return turnResponse({
          user_text: sttFailed ? '（聞き取れませんでした）' : '回答しました',
          ai_text: '次へ',
          stt_failed: sttFailed,
        })
      }
      act(() => { result.current.startRecording() })
      act(() => { result.current.stopRecording() })
    }

    send(true)
    await flush()
    await flush()
    send(false)
    await flush()
    await flush()
    send(true)
    await flush()
    await flush()

    expect(result.current.textContinueMode).toBe(false)
    expect(result.current.handsFreeMode).toBe(true)

    unmount()
  })

  it('文字回答に入ったあと no_audio が来てもトグルを OFF に戻さない（#1831）', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    route = (url, init) => {
      if (!url.endsWith('/turn')) return undefined
      turnBodies.push(init?.body as FormData)
      return turnResponse({ user_text: '', ai_text: '音声がありません' }, { emptyAudio: true })
    }
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()
    expect(result.current.textContinueMode).toBe(true)

    act(() => { result.current.setHandsFreeMode(true) })
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()
    await flush()

    expect(result.current.textContinueMode).toBe(true)
    expect(result.current.handsFreeMode).toBe(true)
    expect(vadEnabled()).toBe(true)

    unmount()
  })

  it('終了するとスコア取得→終了API→ポーリングの順に進み、レポートが届いたら ready にする', async () => {
    route = (url) => {
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: { id: 9, summary: 'よかった' } })
      if (url.includes('/user/weight-scores')) {
        const n = calls.filter(u => u.includes('/user/weight-scores')).length
        return jsonResponse({ weight_scores: [{ category: n === 1 ? 'before' : 'after' }] })
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    await flush()

    expect(setStatus).toHaveBeenLastCalledWith('finished')
    expect(result.current.errorMessage).toBeNull()
    expect(result.current.finishFailed).toBe(false)
    expect(result.current.reportStatus).toBe('ready')
    expect(result.current.report).toEqual({ id: 9, summary: 'よかった' })
    expect(result.current.reportStartedAt).not.toBeNull()
    expect(result.current.scoresBefore).toEqual([{ category: 'before' }])
    expect(result.current.scoresAfter).toEqual([{ category: 'after' }])

    const scoreIdx = calls.findIndex(u => u.includes('/user/weight-scores'))
    const finishIdx = calls.findIndex(u => u.endsWith('/finish'))
    const detailIdx = calls.findIndex(isDetail)
    expect(scoreIdx).toBeLessThan(finishIdx)
    expect(finishIdx).toBeLessThan(detailIdx)
    expect(calls.filter(isDetail)).toHaveLength(1)
    // 前後とも session_id を付けず、バックエンドが選ぶ書き込み先から取る（SOCAIAGENT-744）
    expect(calls.filter(u => u.includes('/user/weight-scores'))).toEqual(['/api/user/weight-scores', '/api/user/weight-scores'])

    unmount()
  })

  it('生成中は進捗を出し、サーバーが失敗と返したら待たずに error にする', async () => {
    let stage = 'generating'
    route = (url) => {
      if (isDetail(url)) return jsonResponse({ session: { id: 1, report_stage: stage, report_percent: 40 }, report: null })
      return undefined
    }
    jest.useFakeTimers({
      doNotFake: ['nextTick', 'queueMicrotask', 'setImmediate', 'performance', 'Date', 'requestAnimationFrame', 'cancelAnimationFrame'],
    })
    try {
      const { result, unmount } = renderSession(fakeMedia())
      await act(async () => { await result.current.handleJoin() })
      await act(async () => {
        await result.current.handleStop()
        await jest.advanceTimersByTimeAsync(0)
      })
      expect(result.current.reportStatus).toBe('pending')
      expect(result.current.reportProgress).not.toBeNull()
      expect(result.current.reportFailedByServer).toBe(false)

      stage = 'failed'
      await act(async () => { await jest.advanceTimersByTimeAsync(3000) })
      expect(result.current.reportFailedByServer).toBe(true)
      expect(result.current.reportStatus).toBe('error')

      // 止まったポーリングはもう叩かない
      const detailCalls = calls.filter(isDetail).length
      await act(async () => { await jest.advanceTimersByTimeAsync(9000) })
      expect(calls.filter(isDetail)).toHaveLength(detailCalls)

      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  it('取得が3回続けて失敗したら error にする', async () => {
    route = (url) => (isDetail(url) ? jsonResponse({ error: 'x' }, false) : undefined)
    jest.useFakeTimers({
      doNotFake: ['nextTick', 'queueMicrotask', 'setImmediate', 'performance', 'Date', 'requestAnimationFrame', 'cancelAnimationFrame'],
    })
    try {
      const { result, unmount } = renderSession(fakeMedia())
      await act(async () => { await result.current.handleJoin() })
      await act(async () => {
        await result.current.handleStop()
        await jest.advanceTimersByTimeAsync(0)
      })
      await act(async () => { await jest.advanceTimersByTimeAsync(3000) })
      expect(result.current.reportStatus).toBe('pending')
      await act(async () => { await jest.advanceTimersByTimeAsync(3000) })
      expect(result.current.reportStatus).toBe('error')
      expect(result.current.reportFailedByServer).toBe(false)

      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  it('再生成に成功したらポーリングをやり直す', async () => {
    let hasReport = false
    route = (url) => {
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: hasReport ? { id: 2 } : null })
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(result.current.reportStatus).toBe('pending')

    hasReport = true
    await act(async () => { await result.current.retryReportPolling() })
    await flush()
    await flush()

    const regenIdx = calls.findIndex(u => u.endsWith('/report/regenerate'))
    expect(regenIdx).toBeGreaterThan(-1)
    expect(calls.slice(regenIdx).some(isDetail)).toBe(true)
    expect(result.current.reportStatus).toBe('ready')
    expect(result.current.report).toEqual({ id: 2 })
    expect(result.current.reportRetryError).toBe('')

    unmount()
  })

  it('終了APIが失敗したら再試行UIだけを出し、レポートのポーリングは始めない（SOCAIAGENT-1064）', async () => {
    route = (url) => (url.endsWith('/finish') ? jsonResponse({ error: 'x' }, false) : undefined)
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(result.current.finishFailed).toBe(true)
    expect(result.current.errorMessage).toBe(FINISH_FAILED_MESSAGE)
    expect(calls.some(isDetail)).toBe(false)

    unmount()
  })

  it('終了の再試行に成功したら再試行UIを消し、ポーリングを始めてレポートを出す（SOCAIAGENT-1064）', async () => {
    let finishOk = false
    route = (url) => {
      if (url.endsWith('/finish') && !finishOk) return jsonResponse({ error: 'x' }, false)
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: { id: 3 } })
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(calls.some(isDetail)).toBe(false)

    finishOk = true
    await act(async () => { await result.current.retryFinish() })
    await flush()
    await flush()

    expect(result.current.finishFailed).toBe(false)
    expect(result.current.errorMessage).toBeNull()
    expect(calls.some(isDetail)).toBe(true)
    expect(result.current.reportStatus).toBe('ready')
    expect(result.current.report).toEqual({ id: 3 })

    unmount()
  })

  it('終了の再試行も失敗したら再試行UIを残し、ポーリングは始めない（SOCAIAGENT-1064）', async () => {
    route = (url) => (url.endsWith('/finish') ? jsonResponse({ error: 'x' }, false) : undefined)
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    await act(async () => { await result.current.retryFinish() })

    expect(result.current.finishFailed).toBe(true)
    expect(result.current.errorMessage).toBe(FINISH_FAILED_MESSAGE)
    expect(result.current.finishRetrying).toBe(false)
    expect(calls.some(isDetail)).toBe(false)

    unmount()
  })

  it('終了の再試行の実行中は finishRetrying になり、重ねて押しても終了APIは1回だけ（SOCAIAGENT-1064）', async () => {
    let releaseFinish: (r: FakeResponse) => void = () => {}
    let finishCount = 0
    route = (url) => {
      if (!url.endsWith('/finish')) return undefined
      finishCount += 1
      if (finishCount === 1) return jsonResponse({ error: 'x' }, false)
      return new Promise<FakeResponse>((resolve) => { releaseFinish = resolve })
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    let first: Promise<void> = Promise.resolve()
    await act(async () => { first = result.current.retryFinish() })
    expect(result.current.finishRetrying).toBe(true)
    await act(async () => { await result.current.retryFinish() })
    expect(finishCount).toBe(2)

    await act(async () => { releaseFinish(jsonResponse({ id: 1 })); await first })
    expect(result.current.finishRetrying).toBe(false)
    expect(result.current.finishFailed).toBe(false)

    unmount()
  })

  it('終了の再試行中に次の面接を始めたら、遅れて成功しても新しい面接を書き換えない（SOCAIAGENT-1064）', async () => {
    let releaseFinish: (r: FakeResponse) => void = () => {}
    let finishCount = 0
    route = (url) => {
      if (!url.endsWith('/finish')) return undefined
      finishCount += 1
      if (finishCount === 1) return jsonResponse({ error: 'x' }, false)
      return new Promise<FakeResponse>((resolve) => { releaseFinish = resolve })
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    let retry: Promise<void> = Promise.resolve()
    await act(async () => { retry = result.current.retryFinish() })
    await act(async () => { await result.current.handleJoin() })
    const detailBefore = calls.filter(isDetail).length
    expect(result.current.reportStatus).toBe('idle')

    await act(async () => { releaseFinish(jsonResponse({ id: 1 })); await retry })
    await flush()

    expect(result.current.reportStatus).toBe('idle')
    expect(calls.filter(isDetail)).toHaveLength(detailBefore)
    expect(result.current.finishRetrying).toBe(false)

    unmount()
  })

  it('レポートの再試行で未終了(400)が返ったら、終了の再試行表示に切り替える（SOCAIAGENT-1064）', async () => {
    route = (url) => {
      if (url.endsWith('/report/regenerate')) {
        return { ...jsonResponse({ message: 'session is not finished' }, false), status: 400 }
      }
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: null })
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(result.current.finishFailed).toBe(false)

    await act(async () => { await result.current.retryReportPolling() })

    expect(result.current.finishFailed).toBe(true)
    expect(result.current.errorMessage).toBe(FINISH_FAILED_MESSAGE)
    expect(result.current.reportRetryError).toBe('')

    unmount()
  })

  it('レポートの再試行が 400 以外で失敗したら、従来どおり再試行失敗の文言を出す', async () => {
    route = (url) => {
      if (url.endsWith('/report/regenerate')) return jsonResponse({ error: 'x' }, false)
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: null })
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    await act(async () => { await result.current.retryReportPolling() })

    expect(result.current.finishFailed).toBe(false)
    expect(result.current.reportRetryError).toBe(REPORT_RETRY_FAILED_MESSAGE)

    unmount()
  })

  it('レポートのメール送信の成否を出す', async () => {
    let sendOk = true
    route = (url) => (url.endsWith('/send-report') ? jsonResponse({ message: 'ok' }, sendOk) : undefined)
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })

    await act(async () => { await result.current.sendReportEmail() })
    expect(result.current.emailSent).toBe(true)
    expect(result.current.emailError).toBe('')
    expect(result.current.emailSending).toBe(false)

    sendOk = false
    await act(async () => { await result.current.sendReportEmail() })
    expect(result.current.emailError).toBe('メールの送信に失敗しました。時間をおいて再度お試しください。')
    expect(result.current.emailSending).toBe(false)

    unmount()
  })

  it('経過時間を数え、残り2分で警告し、時間切れで強制終了する', async () => {
    jest.useFakeTimers({
      doNotFake: ['nextTick', 'queueMicrotask', 'setImmediate', 'performance', 'requestAnimationFrame', 'cancelAnimationFrame'],
    })
    try {
      const { result, unmount } = renderSession(fakeMedia())
      expect(result.current.remainingSeconds).toBe(30 * 60)
      await act(async () => { await result.current.handleJoin() })

      await act(async () => { await jest.advanceTimersByTimeAsync(5000) })
      expect(result.current.elapsedSeconds).toBe(5)
      expect(result.current.remainingSeconds).toBe(30 * 60 - 5)
      expect(result.current.questionElapsedSeconds).toBe(5)
      expect(result.current.sessionWarningShown).toBe(false)

      skipClock((28 * 60 - 6) * 1000)
      await act(async () => { await jest.advanceTimersByTimeAsync(1000) })
      expect(result.current.sessionWarningShown).toBe(true)
      expect(calls.some(u => u.endsWith('/finish'))).toBe(false)

      skipClock((2 * 60 - 1) * 1000)
      await act(async () => { await jest.advanceTimersByTimeAsync(1000) })
      await act(async () => { await jest.advanceTimersByTimeAsync(0) })
      expect(calls.some(u => u.endsWith('/finish'))).toBe(true)
      expect(result.current.errorMessage).toBe(FORCED_STOP_MESSAGE)
      expect(setStatus).toHaveBeenLastCalledWith('finished')
      // 1問あたりの経過は上限（180秒）で止まる
      expect(result.current.questionElapsedSeconds).toBe(180)

      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  const fakeTimersExceptDate = () => jest.useFakeTimers({
    doNotFake: ['nextTick', 'queueMicrotask', 'setImmediate', 'performance', 'requestAnimationFrame', 'cancelAnimationFrame'],
  })

  it('/turn には録音開始時ではなく送信時点の残り時間・経過・質問総数を送る (#2573)', async () => {
    // 冒頭の質問の応答を止めておき、録音中に届かせて質問総数を変える
    let releaseStartTurn: () => void = () => {}
    route = (url) => {
      if (!url.includes('/start-turn')) return undefined
      return new Promise<FakeResponse>(resolve => {
        releaseStartTurn = () => resolve(turnResponse({ ai_text: '自己紹介をお願いします', total_questions: 5 }))
      })
    }
    fakeTimersExceptDate()
    try {
      const { result, unmount } = renderSession(fakeMedia())
      await act(async () => {
        void result.current.handleJoin()
        await jest.advanceTimersByTimeAsync(0)
      })
      expect(calls.some(u => u.includes('/start-turn'))).toBe(true)
      await act(async () => { await jest.advanceTimersByTimeAsync(10_000) })

      // 10秒時点で録音を始め、その間に冒頭の質問(総数5)が届き、さらに20秒たってから送る
      act(() => { result.current.startRecording() })
      await act(async () => {
        releaseStartTurn()
        await jest.advanceTimersByTimeAsync(20_000)
      })
      expect(result.current.totalQuestionCount).toBe(5)
      act(() => { result.current.stopRecording() })
      await act(async () => { await jest.advanceTimersByTimeAsync(0) })

      const body = turnBodies[0]
      expect(body.get('remaining_seconds')).toBe(String(30 * 60 - 30))
      expect(body.get('question_elapsed_seconds')).toBe('30')
      expect(body.get('total_questions')).toBe('5')
      expect(body.get('question_index')).toBe('1')

      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  it('時間切れの後片付けが録画の取得を待つ間もタイマーで終了処理を重ねない (#2573)', async () => {
    let releaseVideo: () => void = () => {}
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockImplementation(
      () => new Promise<null>(resolve => { releaseVideo = () => resolve(null) }),
    )
    fakeTimersExceptDate()
    try {
      const { result, unmount } = renderSession(media)
      await act(async () => { await result.current.handleJoin() })

      // 時間切れ後、録画の取得が返るまでにタイマーが何度も鳴る
      skipClock(30 * 60 * 1000)
      await act(async () => { await jest.advanceTimersByTimeAsync(5000) })
      await act(async () => {
        releaseVideo()
        await jest.advanceTimersByTimeAsync(0)
      })
      await act(async () => { await jest.advanceTimersByTimeAsync(0) })

      expect(media.stopAndCollectVideoBlob).toHaveBeenCalledTimes(1)
      expect(calls.filter(u => u.endsWith('/finish'))).toHaveLength(1)
      expect(result.current.errorMessage).toBe(FORCED_STOP_MESSAGE)

      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  it('もう一度参加したら、前回のメール送信・動画アップロード・スコア比較を初期値へ戻す (SOCAIAGENT-801)', async () => {
    route = (url) => {
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: { id: 9, summary: 'よかった' } })
      if (url.endsWith('/send-report')) return jsonResponse({ message: 'ok' })
      if (url.includes('/user/weight-scores')) return jsonResponse({ weight_scores: [{ category: 'x' }] })
      return undefined
    }
    // 録画の送信は fetch ではなく XHR なので、差し替えないと jsdom が実際に localhost へ送り、
    // 失敗が返る時刻がマシンの混み具合で変わる
    jest.spyOn(interviewApi, 'uploadVideo').mockRejectedValue(new Error('アップロードに失敗しました (HTTP 500)'))
    const media = fakeMedia()
    // 200MB超の動画を返し、アップロード失敗とサイズ警告を前回の状態として残す
    const big = new Blob(['v'])
    Object.defineProperty(big, 'size', { value: 201 * 1024 * 1024 })
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValue(big)
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { await result.current.sendReportEmail() })
    await flush()
    await flush()

    expect(result.current.emailSent).toBe(true)
    expect(result.current.scoresBefore).not.toBeNull()
    expect(result.current.scoresAfter).not.toBeNull()
    expect(result.current.videoUploadStatus).toBe('error')
    expect(result.current.videoSizeWarning).not.toBeNull()

    await act(async () => { await result.current.handleJoin() })

    expect(result.current.emailSent).toBe(false)
    expect(result.current.emailError).toBe('')
    expect(result.current.scoresBefore).toBeNull()
    expect(result.current.scoresAfter).toBeNull()
    expect(result.current.videoUploadStatus).toBe('idle')
    expect(result.current.videoUploadProgress).toBe(0)
    expect(result.current.videoSizeWarning).toBeNull()
    expect(result.current.finishFailed).toBe(false)

    unmount()
  })

  /** 解決を手元で握れる Promise */
  const deferred = <T,>() => {
    let resolve!: (v: T) => void
    let reject!: (e: unknown) => void
    const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
    return { promise, resolve, reject }
  }

  it('ターン待ちのあいだに再参加しても、古いセッションの finishSession は呼ぶ (SOCAIAGENT-801)', async () => {
    const turnGate = deferred<void>()
    route = async (url) => {
      if (url.includes('/turn') && !url.includes('start-turn')) {
        await turnGate.promise
        return turnResponse({ user_text: '最後', ai_text: 'ありがとう' })
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    act(() => { result.current.startRecording() })
    act(() => { result.current.stopRecording() })
    await flush()

    let stopDone!: Promise<void>
    await act(async () => {
      stopDone = result.current.handleStop()
      await flush()
    })
    expect(calls.some(u => u.endsWith('/finish'))).toBe(false)

    await act(async () => { await result.current.handleJoin() })
    expect(result.current.reportStatus).toBe('idle')

    await act(async () => { turnGate.resolve(); await stopDone; await flush() })

    expect(calls.filter(u => u.endsWith('/finish'))).toHaveLength(1)
    expect(result.current.reportStatus).toBe('idle')
    expect(result.current.report).toBeNull()

    unmount()
  })

  it('終了処理の待ちのあいだに再参加しても、古いセッションのレポート取得を始めない (SOCAIAGENT-801)', async () => {
    const finish = deferred<void>()
    let detailCalls = 0
    route = async (url) => {
      if (url.endsWith('/finish')) {
        await finish.promise
        return jsonResponse({})
      }
      if (isDetail(url)) {
        detailCalls++
        return jsonResponse({ session: { id: 1 }, report: { id: 9, summary: '古い' } })
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    let stopDone!: Promise<void>
    await act(async () => {
      stopDone = result.current.handleStop()
      await flush()
    })
    expect(result.current.reportStatus).toBe('pending')

    await act(async () => { await result.current.handleJoin() })
    expect(result.current.reportStatus).toBe('idle')

    await act(async () => { finish.resolve(); await stopDone; await flush() })

    expect(result.current.reportStatus).toBe('idle')
    expect(result.current.report).toBeNull()
    expect(detailCalls).toBe(0)

    unmount()
  })

  it('生成待ちのまま再開始しても、前回のレポート取得が次の面接を書き換えない (SOCAIAGENT-801)', async () => {
    const gate = deferred<void>()
    route = async (url) => {
      if (isDetail(url)) {
        await gate.promise
        return jsonResponse({ session: { id: 1 }, report: { id: 9, summary: '前回' } })
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    expect(result.current.reportStatus).toBe('pending')

    await act(async () => { await result.current.handleJoin() })
    await act(async () => { gate.resolve(); await new Promise(r => setTimeout(r, 0)) })
    await flush()

    expect(result.current.report).toBeNull()
    expect(result.current.reportStatus).toBe('idle')
    expect(result.current.scoresAfter).toBeNull()

    unmount()
  })

  it('面接後スコアの取得中に再開始しても、遅れて届いた結果を次の面接へ出さない (SOCAIAGENT-801)', async () => {
    const gate = deferred<void>()
    let scoreCalls = 0
    route = async (url) => {
      if (isDetail(url)) return jsonResponse({ session: { id: 1 }, report: { id: 9 } })
      if (url.includes('/user/weight-scores')) {
        scoreCalls++
        // 1回目は面接前、2回目（面接後）だけ握る
        if (scoreCalls === 2) await gate.promise
        return jsonResponse({ weight_scores: [{ category: 'old' }] })
      }
      return undefined
    }
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(result.current.reportStatus).toBe('ready')

    await act(async () => { await result.current.handleJoin() })
    await act(async () => { gate.resolve(); await new Promise(r => setTimeout(r, 0)) })
    await flush()

    expect(result.current.scoresAfter).toBeNull()

    unmount()
  })

  const bigVideo = () => new Blob(['v'])

  it('遅れた動画アップロードの完了が次の面接の表示を書き換えない (SOCAIAGENT-801)', async () => {
    const upload = deferred<{ video_id: number; status: string }>()
    jest.spyOn(interviewApi, 'uploadVideo').mockReturnValue(upload.promise)
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    expect(result.current.videoUploadStatus).toBe('uploading')

    await act(async () => { await result.current.handleJoin() })
    expect(result.current.videoUploadStatus).toBe('idle')
    await act(async () => { upload.resolve({ video_id: 1, status: 'ok' }); await new Promise(r => setTimeout(r, 0)) })

    expect(result.current.videoUploadStatus).toBe('idle')

    unmount()
  })

  it('遅れた動画アップロードの失敗・進捗も次の面接の表示を書き換えない (SOCAIAGENT-801)', async () => {
    const upload = deferred<{ video_id: number; status: string }>()
    let onProgress: ((p: number) => void) | undefined
    jest.spyOn(interviewApi, 'uploadVideo').mockImplementation((_s, _b, cb) => {
      onProgress = cb
      return upload.promise
    })
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { onProgress?.(55); upload.reject(new Error('x')); await new Promise(r => setTimeout(r, 0)) })

    expect(result.current.videoUploadStatus).toBe('idle')
    expect(result.current.videoUploadProgress).toBe(0)

    unmount()
  })

  it('動画アップロードの失敗は、失敗した段階つきで Sentry に送る (SOCAIAGENT-843)', async () => {
    const err = new VideoUploadError('put', new Error('アップロードに失敗しました (HTTP 403)'))
    jest.spyOn(interviewApi, 'uploadVideo').mockRejectedValue(err)
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(result.current.videoUploadStatus).toBe('error')
    expect(Sentry.captureException).toHaveBeenCalledWith(err, expect.objectContaining({
      tags: { feature: 'interview_video_upload', video_upload_stage: 'put' },
    }))

    unmount()
  })

  it('段階の分からない失敗は unknown として送る (SOCAIAGENT-843)', async () => {
    jest.spyOn(interviewApi, 'uploadVideo').mockRejectedValue(new Error('x'))
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(Sentry.captureException).toHaveBeenLastCalledWith(expect.any(Error), {
      tags: { feature: 'interview_video_upload', video_upload_stage: 'unknown' },
      extra: { size_mb: expect.any(Number) },
    })

    unmount()
  })

  it('同じ面接の動画アップロード完了は反映される (SOCAIAGENT-801)', async () => {
    const upload = deferred<{ video_id: number; status: string }>()
    jest.spyOn(interviewApi, 'uploadVideo').mockReturnValue(upload.promise)
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { upload.resolve({ video_id: 1, status: 'ok' }); await new Promise(r => setTimeout(r, 0)) })

    expect(result.current.videoUploadStatus).toBe('done')

    unmount()
  })

  it('2回目を録画なしで終えても、前回の動画アップロードの状態は出ない (SOCAIAGENT-801)', async () => {
    jest.spyOn(interviewApi, 'uploadVideo').mockResolvedValue({ video_id: 1, status: 'ok' })
    const media = fakeMedia()
    ;(media.stopAndCollectVideoBlob as jest.Mock).mockResolvedValueOnce(bigVideo())
    const { result, unmount } = renderSession(media)
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()
    expect(result.current.videoUploadStatus).toBe('done')

    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(result.current.videoUploadStatus).toBe('idle')

    unmount()
  })

  it('終了後に再び参加すれば、もう一度終了できる (#2573)', async () => {
    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await act(async () => { await result.current.handleJoin() })
    await act(async () => { await result.current.handleStop() })
    await flush()

    expect(calls.filter(u => u.endsWith('/finish'))).toHaveLength(2)

    unmount()
  })

  it('終了せずに入り直しても前回のタイマーは残らず、画面を離れたあとに時間切れの終了処理を呼ばない', async () => {
    fakeTimersExceptDate()
    try {
      const timerFinishes: string[] = []
      route = (url, init) => {
        // アンマウント時の keepalive の終了（SOCAIAGENT-1060）は意図した送信なので除く
        if (url.endsWith('/finish') && init?.keepalive !== true) timerFinishes.push(url)
        return undefined
      }
      const { result, unmount } = renderSession(fakeMedia())
      await act(async () => { await result.current.handleJoin() })
      await act(async () => { await result.current.handleJoin() })
      unmount()

      // 画面を離れたあとで時間切れの時刻を過ぎても、どのタイマーも終了APIを呼ばない
      skipClock(30 * 60 * 1000)
      await act(async () => { await jest.advanceTimersByTimeAsync(2000) })

      expect(timerFinishes).toHaveLength(0)
    } finally {
      jest.useRealTimers()
    }
  })

  it('残り2分の警告は1回だけ立てる (#2573)', async () => {
    // useInterviewClock が setState に true を渡した回数を数える（true を渡すのは警告だけ）
    // 名前空間 import は複製になりスパイが届かないので、フックと同じモジュール本体を差し替える
    const ReactModule = jest.requireActual<typeof import('react')>('react')
    const realUseState = ReactModule.useState
    let trueCalls = 0
    jest.spyOn(ReactModule, 'useState').mockImplementation(((initial: unknown) => {
      const [value, set] = realUseState(initial)
      const counted = (v: unknown) => { if (v === true) trueCalls++; set(v) }
      return [value, counted]
    }) as typeof ReactModule.useState)
    fakeTimersExceptDate()
    try {
      const handleStop = jest.fn().mockResolvedValue(undefined)
      const { result, unmount } = renderHook(() => useInterviewClock({ selectedPosition, handleStop }))
      act(() => { result.current.startTimer() })
      // 残り2分の手前まで時計を飛ばし、そこから境目をまたいで10回鳴らす
      skipClock((28 * 60 - 5) * 1000)
      await act(async () => { await jest.advanceTimersByTimeAsync(15_000) })

      expect(result.current.sessionWarningShown).toBe(true)
      expect(trueCalls).toBe(1)

      if (result.current.timerRef.current) clearInterval(result.current.timerRef.current)
      unmount()
    } finally {
      jest.useRealTimers()
    }
  })

  it('アンマウントでレポートのポーリングを止める', async () => {
    route = (url) => (isDetail(url) ? jsonResponse({ session: { id: 1 }, report: null }) : undefined)
    fakeTimersExceptDate()
    try {
      const { result, unmount } = renderSession(fakeMedia())
      await act(async () => { await result.current.handleJoin() })
      await act(async () => {
        await result.current.handleStop()
        await jest.advanceTimersByTimeAsync(3000)
      })
      const detailCalls = calls.filter(isDetail).length
      expect(detailCalls).toBeGreaterThan(0)

      unmount()
      await act(async () => { await jest.advanceTimersByTimeAsync(9000) })
      expect(calls.filter(isDetail)).toHaveLength(detailCalls)
    } finally {
      jest.useRealTimers()
    }
  })

  it('AudioContext があれば応答音声の再生中だけ aiSpeaking を立てる', async () => {
    let ended: (() => void) | null = null
    HTMLMediaElement.prototype.play = jest.fn(function (this: HTMLMediaElement) {
      ended = () => this.onended?.(new Event('ended'))
      return Promise.resolve()
    })
    const close = jest.fn().mockResolvedValue(undefined)
    class FakeAudioContext {
      state = 'running'
      outputLatency = 0
      baseLatency = 0
      destination = {}
      resume = jest.fn().mockResolvedValue(undefined)
      close = close
      createMediaElementSource() { return { connect: jest.fn() } }
      createAnalyser() {
        return { fftSize: 0, smoothingTimeConstant: 0, connect: jest.fn(), getByteTimeDomainData: jest.fn() }
      }
    }
    Object.assign(globalThis, { AudioContext: FakeAudioContext })

    const { result, unmount } = renderSession(fakeMedia())
    await act(async () => {
      void result.current.handleJoin()
      for (let i = 0; i < 20 && !ended; i++) await new Promise(resolve => setTimeout(resolve, 0))
    })
    expect(ended).not.toBeNull()
    expect(result.current.aiSpeaking).toBe(true)

    act(() => { ended?.() })
    expect(result.current.aiSpeaking).toBe(false)
    expect(result.current.aiLevel).toBe(0)

    // アンマウントで AudioContext を閉じ、メディアを止める
    unmount()
    expect(close).toHaveBeenCalled()
  })

  it('アンマウントでメディアを止める', () => {
    const media = fakeMedia()
    const { unmount } = renderSession(media)
    unmount()
    expect(media.stopStream).toHaveBeenCalledTimes(1)
  })
})
