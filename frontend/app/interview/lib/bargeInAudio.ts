/** 16kHz・16bit で最大23.04MB。音声認識の25MB上限に余裕を残す。 */
const MAX_ANSWER_SECONDS = 12 * 60

export type BargeInStatus = 'loading' | 'ready' | 'unavailable' | 'recordingFailed'

/** 700ms の発話判定に先立つ声も残せるよう、直近約1秒分を保持する。 */
export function createBargeInAudio(sampleRate: number) {
  const recent: Int16Array[] = []
  let recentSamples = 0
  let recording: Int16Array[] | null = null
  let recordedSamples = 0
  const maxSamples = sampleRate * MAX_ANSWER_SECONDS

  const clear = () => {
    recent.length = 0
    recentSamples = 0
  }

  return {
    push(samples: Int16Array, duringQuestion: boolean) {
      if (recording) {
        const remaining = maxSamples - recordedSamples
        recording.push(samples.length > remaining ? samples.subarray(0, remaining) : samples)
        recordedSamples += Math.min(samples.length, remaining)
        return recordedSamples === maxSamples
      } else if (duringQuestion) {
        recent.push(samples)
        recentSamples += samples.length
        while (recentSamples - recent[0].length >= sampleRate) {
          recentSamples -= recent[0].length
          recent.shift()
        }
      } else {
        clear()
      }
      return false
    },
    clear,
    start() {
      if (recentSamples === 0 || recording) return null
      recording = recent.slice()
      recordedSamples = recentSamples
      clear()
      return {
        finish() {
          const chunks = recording ?? []
          recording = null
          return encodeWav(chunks, sampleRate)
        },
        discard() { recording = null },
      }
    },
  }
}

export type BargeInRecording = NonNullable<ReturnType<ReturnType<typeof createBargeInAudio>['start']>>

function encodeWav(chunks: Int16Array[], sampleRate: number): Blob {
  const dataSize = chunks.reduce((total, chunk) => total + chunk.byteLength, 0)
  const audio = new ArrayBuffer(44 + dataSize)
  const view = new DataView(audio)
  view.setUint32(0, 0x52494646) // RIFF
  view.setUint32(4, audio.byteLength - 8, true)
  view.setUint32(8, 0x57415645) // WAVE
  view.setUint32(12, 0x666d7420) // fmt
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true) // PCM
  view.setUint16(22, 1, true) // モノラル
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  view.setUint32(36, 0x64617461) // data
  view.setUint32(40, dataSize, true)
  let offset = 44
  for (const chunk of chunks) {
    for (const sample of chunk) {
      view.setInt16(offset, sample, true)
      offset += 2
    }
  }
  return new Blob([audio], { type: 'audio/wav' })
}
