export interface TransferTiming {
  /** ブラウザへ流したバイト数 */
  bytes: number
  /** Backend へ送ってから、応答の先頭（ヘッダー）が届くまでの時間(ms) */
  waitedMs: number
  /** 応答の先頭が届いてから、ブラウザへ流し終わるまでの時間(ms) */
  streamMs: number
}

interface MeasureOptions {
  waitedMs: number
  now?: () => number
  onDone: (timing: TransferTiming) => void
}

/**
 * 応答の本文をそのまま流しながら、流したバイト数と所要時間を測る。
 *
 * 面接の応答音声の受け取りが遅い原因が BFF より前（Backend）か後ろ（ALB・回線）かを、
 * 本番のログで切り分けるためのもの (SOCAIAGENT-718)。Backend の処理時間は
 * `waitedMs` に出て、ブラウザが読み取る速さは `streamMs` に出る
 * （受け取り側が読むまで流れが止まるので、遅い回線では `streamMs` が伸びる）。
 * 受け取り側が途中でやめたときは流し切れていないので通知しない。
 *
 * 制約: `streamMs` は最後のチャンクを受け取り側が読み切る前に確定する。応答が1チャンクに
 * 収まるほど小さいと、実際より短く出る（音声は約300KBで複数チャンクになるので誤差は小さい）。
 * 計測の失敗で応答を壊さないよう、`onDone` が投げた例外は握りつぶす。
 */
export function measureTransfer(
  body: ReadableStream<Uint8Array>,
  { waitedMs, now = Date.now, onDone }: MeasureOptions,
): ReadableStream<Uint8Array> {
  const startedAt = now()
  let bytes = 0
  return body.pipeThrough(
    new TransformStream<Uint8Array, Uint8Array>({
      transform(chunk, controller) {
        bytes += chunk.byteLength
        controller.enqueue(chunk)
      },
      flush() {
        try {
          onDone({ bytes, waitedMs, streamMs: now() - startedAt })
        } catch {
          // 計測のログが失敗しても、面接の音声応答は最後まで流す
        }
      },
    }),
  )
}
