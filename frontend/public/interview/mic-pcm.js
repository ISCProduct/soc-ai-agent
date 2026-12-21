/* global AudioWorkletProcessor, sampleRate, registerProcessor */

// マイクのみをモノラルPCMにする。回答音声のサイズを抑えるため16kHzに落とす。
class MicPcmProcessor extends AudioWorkletProcessor {
  outputRate = Math.min(sampleRate, 16000)
  block = new Int16Array(Math.round(this.outputRate / 100))
  index = 0
  phase = 0
  sum = 0
  count = 0

  process(inputs) {
    const mono = inputs[0]?.[0]
    if (!mono) return true
    for (const sample of mono) {
      this.sum += sample
      this.count++
      this.phase += this.outputRate
      if (this.phase < sampleRate) continue

      this.phase -= sampleRate
      const averaged = Math.max(-1, Math.min(1, this.sum / this.count))
      this.block[this.index++] = Math.round(averaged * 32767)
      this.sum = 0
      this.count = 0
      if (this.index === this.block.length) {
        this.port.postMessage(this.block, [this.block.buffer])
        this.block = new Int16Array(Math.round(this.outputRate / 100))
        this.index = 0
      }
    }
    return true
  }
}

registerProcessor('interview-mic-pcm', MicPcmProcessor)
