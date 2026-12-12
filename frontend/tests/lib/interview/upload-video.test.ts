/** @jest-environment jsdom */

import { interviewApi, VideoUploadError } from '@/lib/interview'

/**
 * 録画はブラウザから S3 へ直接送る（SOCAIAGENT-830）。
 * 署名付き URL への PUT にはログインのヘッダを付けず、形式は署名と同じ値にする。
 * 完了確認が 409（まだ届いていない）なら1回だけやり直す。
 */

jest.mock('@/lib/auth', () => ({
  authService: {
    ensureFreshUserToken: jest.fn().mockResolvedValue(undefined),
    getUserFetchHeaders: () => ({ 'X-User-Token': 't' }),
  },
}))

type Put = { method: string; url: string; headers: Record<string, string>; body: unknown }

class FakeXHR {
  static last: Put | null = null
  static status = 200
  method = ''
  url = ''
  headers: Record<string, string> = {}
  status = 0
  responseText = ''
  timeout = 0
  upload: { onprogress: ((e: ProgressEvent) => void) | null } = { onprogress: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  ontimeout: (() => void) | null = null
  open(method: string, url: string) { this.method = method; this.url = url }
  setRequestHeader(k: string, v: string) { this.headers[k] = v }
  send(body: unknown) {
    FakeXHR.last = { method: this.method, url: this.url, headers: this.headers, body }
    this.upload.onprogress?.({ lengthComputable: true, loaded: 5, total: 10 } as ProgressEvent)
    this.status = FakeXHR.status
    this.responseText = JSON.stringify({ video_id: 5, status: 'uploading' })
    this.onload?.()
  }
}

function json(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as Response
}

describe('録画の直接アップロード', () => {
  const originalFetch = global.fetch
  const originalXHR = global.XMLHttpRequest

  beforeEach(() => {
    process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN = 'https://bucket.example.test'
    FakeXHR.last = null
    FakeXHR.status = 200
    global.XMLHttpRequest = FakeXHR as unknown as typeof XMLHttpRequest
  })
  afterEach(() => {
    delete process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN
    global.fetch = originalFetch
    global.XMLHttpRequest = originalXHR
    jest.useRealTimers()
  })

  it('URL をもらい、S3 へ PUT し、完了を確かめる', async () => {
    const calls: { url: string; body?: string }[] = []
    global.fetch = jest.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(url), body: init?.body as string | undefined })
      if (String(url).endsWith('/videos/uploads')) {
        return json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' })
      }
      return json(200, { video_id: 4, status: 'done' })
    }) as typeof fetch
    const progress: number[] = []

    const blob = new Blob(['0123456789'], { type: 'video/webm;codecs=vp9,opus' })
    const result = await interviewApi.uploadVideo(9, blob, (p) => progress.push(p))

    expect(result).toEqual({ video_id: 4, status: 'done' })
    expect(JSON.parse(calls[0].body ?? '{}')).toEqual({ size_bytes: 10, mime_type: 'video/webm' })
    expect(FakeXHR.last?.method).toBe('PUT')
    expect(FakeXHR.last?.url).toBe('https://upload.example.test/signed')
    expect(FakeXHR.last?.headers).toEqual({ 'Content-Type': 'video/webm' })
    expect(calls[1].url).toBe('/api/bff/interviews/9/videos/4/complete')
    expect(progress).toEqual([50])
  })

  it('完了確認が 409 なら1回だけやり直す', async () => {
    jest.useFakeTimers()
    let completes = 0
    global.fetch = jest.fn(async (url: RequestInfo | URL) => {
      if (String(url).endsWith('/videos/uploads')) {
        return json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/mp4' })
      }
      completes++
      return completes === 1 ? json(409, { message: 'not yet' }) : json(200, { video_id: 4, status: 'done' })
    }) as typeof fetch

    const pending = interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/mp4' }))
    await jest.advanceTimersByTimeAsync(3_000)

    await expect(pending).resolves.toEqual({ video_id: 4, status: 'done' })
    expect(completes).toBe(2)
  })

  it('S3 が拒否したら失敗にする', async () => {
    FakeXHR.status = 403
    global.fetch = jest.fn(async () =>
      json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' }),
    ) as typeof fetch

    await expect(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' }))).rejects.toThrow('HTTP 403')
    expect(global.fetch).toHaveBeenCalledTimes(1) // 完了確認は呼ばない
  })

  it('送り先が設定されていない環境では、従来どおりサーバー経由で送る', async () => {
    delete process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN
    global.fetch = jest.fn() as typeof fetch

    const result = await interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' }))

    expect(result).toEqual({ video_id: 5, status: 'uploading' })
    expect(global.fetch).not.toHaveBeenCalled()
    expect(FakeXHR.last?.method).toBe('POST')
    expect(FakeXHR.last?.url).toBe('/api/bff/interviews/9/upload-video')
    expect(FakeXHR.last?.headers).toEqual({ 'X-User-Token': 't' })
  })

  // 本番で録画が残らない原因を追えるよう、どの段階で失敗したかを例外に持たせる（SOCAIAGENT-843）
  describe('失敗した段階', () => {
    async function stageOf(p: Promise<unknown>): Promise<string> {
      const err = await p.then(() => null, (e: unknown) => e)
      expect(err).toBeInstanceOf(VideoUploadError)
      return (err as VideoUploadError).stage
    }

    it('元の例外を cause に残し、メッセージは変えない', async () => {
      FakeXHR.status = 403
      global.fetch = jest.fn(async () =>
        json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' }),
      ) as typeof fetch
      const err = await interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })).then(() => null, (e: unknown) => e)
      expect((err as Error).message).toBe('アップロードに失敗しました (HTTP 403)')
      expect((err as Error).cause).toBeInstanceOf(Error)
    })

    it('URL の発行に失敗したら begin', async () => {
      global.fetch = jest.fn(async () => json(500, { message: 'x' })) as typeof fetch
      expect(await stageOf(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })))).toBe('begin')
    })

    it('S3 への PUT に失敗したら put', async () => {
      FakeXHR.status = 403
      global.fetch = jest.fn(async () =>
        json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' }),
      ) as typeof fetch
      expect(await stageOf(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })))).toBe('put')
    })

    it('完了確認に失敗したら complete', async () => {
      global.fetch = jest.fn(async (url: RequestInfo | URL) =>
        String(url).endsWith('/videos/uploads')
          ? json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' })
          : json(500, { message: 'x' }),
      ) as typeof fetch
      expect(await stageOf(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })))).toBe('complete')
    })

    it('やり直しても 409（まだ届いていない）なら complete_pending', async () => {
      jest.useFakeTimers()
      global.fetch = jest.fn(async (url: RequestInfo | URL) =>
        String(url).endsWith('/videos/uploads')
          ? json(201, { video_id: 4, upload_url: 'https://upload.example.test/signed', content_type: 'video/webm' })
          : json(409, { message: 'not yet' }),
      ) as typeof fetch
      const pending = stageOf(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })))
      await jest.advanceTimersByTimeAsync(3_000)
      expect(await pending).toBe('complete_pending')
    })

    it('サーバー経由の送信に失敗したら legacy', async () => {
      delete process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN
      FakeXHR.status = 400
      expect(await stageOf(interviewApi.uploadVideo(9, new Blob(['x'], { type: 'video/webm' })))).toBe('legacy')
    })
  })
})
