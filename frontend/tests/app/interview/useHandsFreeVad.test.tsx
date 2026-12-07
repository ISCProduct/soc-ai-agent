/**
 * @jest-environment jsdom
 */
/**
 * ハンズフリー録音の開始で isRecording が変わっても、VAD を作り直さない。
 * 作り直すと未録音に戻り、無音での自動停止・送信ができない。
 */
import { act, renderHook } from '@testing-library/react'
import { useRef } from 'react'

import { useHandsFreeVad } from '@/app/interview/hooks/useHandsFreeVad'
import { MIN_RECORDING_MS, SILENCE_MS, WARMUP_FRAMES } from '@/app/interview/lib/vadDecision'

let level = 0

class FakeAudioContext {
  state = 'running'
  createMediaStreamSource() {
    return { connect: jest.fn(), disconnect: jest.fn() }
  }
  createAnalyser() {
    return {
      fftSize: 512,
      getFloatTimeDomainData: (buf: Float32Array) => {
        buf.fill(level)
      },
      connect: jest.fn(),
    }
  }
  close() {
    return Promise.resolve()
  }
}

function Hook(props: { isRecording: boolean; onStart: () => void; onStop: () => void }) {
  const streamRef = useRef<MediaStream | null>({} as MediaStream)
  const isRecordingRef = useRef(props.isRecording)
  isRecordingRef.current = props.isRecording
  const turnPendingRef = useRef(false)
  const aiSpeakingRef = useRef(false)
  useHandsFreeVad({
    handsFreeMode: true,
    isRecording: props.isRecording,
    status: 'connected',
    streamRef,
    isRecordingRef,
    turnPendingRef,
    aiSpeakingRef,
    startRecording: props.onStart,
    stopRecording: props.onStop,
    discardRecording: () => {},
  })
  return null
}

describe('useHandsFreeVad', () => {
  const frames: FrameRequestCallback[] = []
  let now = 1_000

  beforeEach(() => {
    level = 0.001
    now = 1_000
    frames.length = 0
    Object.assign(globalThis, { AudioContext: FakeAudioContext })
    jest.spyOn(Date, 'now').mockImplementation(() => now)
    jest.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      frames.push(cb)
      return frames.length
    })
    jest.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {})
  })

  afterEach(() => {
    jest.restoreAllMocks()
  })

  function pump(n = 1) {
    for (let i = 0; i < n; i++) {
      const cb = frames.shift()
      if (!cb) break
      act(() => { cb(now) })
    }
  }

  it('録音開始で作り直しても、その後の無音で自動停止する', () => {
    const onStart = jest.fn()
    const onStop = jest.fn()
    const { rerender } = renderHook(
      (props: { isRecording: boolean }) => Hook({ ...props, onStart, onStop }),
      { initialProps: { isRecording: false } },
    )

    level = 0.001
    pump(WARMUP_FRAMES + 1)
    level = 0.2
    pump(1)
    expect(onStart).toHaveBeenCalledTimes(1)

    rerender({ isRecording: true })
    level = 0
    now += MIN_RECORDING_MS
    pump(1)
    now += SILENCE_MS
    pump(1)
    expect(onStop).toHaveBeenCalledTimes(1)
  })
})
