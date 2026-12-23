/**
 * @jest-environment jsdom
 */
import { TextDecoder, TextEncoder } from 'util'
import { act, renderHook, waitFor } from '@testing-library/react'
import { useResumePage } from '@/app/resume/hooks/useResumePage'

// jsdom には TextEncoder / TextDecoder が無い（ストリームの解析で使う）
Object.assign(global, { TextEncoder, TextDecoder })

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getUserFetchHeaders: () => ({}),
    getStoredUser: () => ({ user_id: 'u1' }),
  },
}))

describe('useResumePage handleUpload (#948)', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('再アップロード時に直前のレビュー関連stateを全てリセットする', async () => {
    const { result } = renderHook(() => useResumePage())

    // #1055 でアップロード前バリデーションが入ったため、送信元を設定しておく
    act(() => {
      result.current.setSourceUrl('https://example.com/resume.pdf')
    })

    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewError).not.toBe('')

    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ document: { id: 1 } }),
    } as unknown as Response)

    await act(async () => {
      await result.current.handleUpload()
    })

    expect(result.current.reviewError).toBe('')
    expect(result.current.reviewLoading).toBe(false)
    expect(result.current.annotateError).toBe('')
    expect(result.current.ragReport).toBe('')
    expect(result.current.scoresBefore).toBeNull()
    expect(result.current.scoresAfter).toBeNull()
    expect(result.current.documentId).toBe(1)

    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      text: async () => 'upload failed',
    } as unknown as Response)

    await act(async () => {
      await result.current.handleUpload()
    })
    expect(result.current.documentId).toBeNull()
  })
})

describe('useResumePage handleUpload バリデーション (#1055)', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('ファイルもURLも未設定なら送信せずメッセージを表示する', async () => {
    const fetchMock = jest.fn()
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())

    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).not.toHaveBeenCalled()
    expect(result.current.uploadError).toBe('ファイルを選択するかURLを入力してください')
    expect(result.current.loading).toBe(false)
  })

  it('URLが空白のみでも未入力として扱う', async () => {
    const fetchMock = jest.fn()
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())

    act(() => {
      result.current.setSourceUrl('   ')
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).not.toHaveBeenCalled()
    expect(result.current.uploadError).toBe('ファイルを選択するかURLを入力してください')
  })

  it('バリデーションで弾いたときは既存のレビュー結果を消さない', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ document: { id: 42 } }),
    } as unknown as Response)
    const { result } = renderHook(() => useResumePage())

    act(() => {
      result.current.setSourceUrl('https://example.com/resume.pdf')
    })
    await act(async () => {
      await result.current.handleUpload()
    })
    expect(result.current.documentId).toBe(42)

    // 送信元を消してから再度アップロードを試みる
    act(() => {
      result.current.setSourceUrl('')
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(result.current.uploadError).toBe('ファイルを選択するかURLを入力してください')
    expect(result.current.documentId).toBe(42) // 直前の結果が残っている
  })

  it('URLが設定されていれば送信する', async () => {
    const fetchMock = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ document: { id: 7 } }),
    } as unknown as Response)
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())

    act(() => {
      result.current.setSourceUrl('https://example.com/resume.pdf')
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(result.current.documentId).toBe(7)
  })

  it('ファイルが選択されていれば送信する', async () => {
    const fetchMock = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ document: { id: 8 } }),
    } as unknown as Response)
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())

    act(() => {
      result.current.setFile(new File(['x'], 'resume.pdf', { type: 'application/pdf' }))
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(result.current.documentId).toBe(8)
  })
})

describe('useResumePage handleUpload のサイズ上限 (SOCAIAGENT-844)', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('30MB を超えるファイルは送らず、日本語で上限を伝える', async () => {
    const fetchMock = jest.fn()
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())
    const big = new File(['x'], 'resume.pdf', { type: 'application/pdf' })
    Object.defineProperty(big, 'size', { value: 30 * 1024 * 1024 + 1 })

    act(() => {
      result.current.setFile(big)
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).not.toHaveBeenCalled()
    expect(result.current.uploadError).toBe('ファイルが大きすぎます（上限 30MB）。ページ数を減らすか、画質を下げて保存し直してください')
  })

  it('ちょうど 30MB は送る', async () => {
    const fetchMock = jest.fn().mockResolvedValue({ ok: true, json: async () => ({ document: { id: 3 } }) } as unknown as Response)
    global.fetch = fetchMock as unknown as typeof fetch
    const { result } = renderHook(() => useResumePage())
    const edge = new File(['x'], 'resume.pdf', { type: 'application/pdf' })
    Object.defineProperty(edge, 'size', { value: 30 * 1024 * 1024 })

    act(() => {
      result.current.setFile(edge)
    })
    await act(async () => {
      await result.current.handleUpload()
    })

    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe('useResumePage handleReview のストリーム中断 (SOCAIAGENT-664)', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  // jsdom には Response / ReadableStream が無いので、必要な形だけの応答を作る
  const sse = (...events: object[]) => {
    const chunks = events.map((e) => new TextEncoder().encode(`data: ${JSON.stringify(e)}\n\n`))
    return {
      ok: true,
      body: {
        getReader: () => ({
          read: async () => (chunks.length ? { done: false, value: chunks.shift() } : { done: true, value: undefined }),
          cancel: async () => undefined,
        }),
      },
    } as unknown as Response
  }
  const json = (body: unknown) => ({ ok: true, json: async () => body }) as unknown as Response

  async function setup(reviewResponse: () => Response) {
    global.fetch = jest.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/resume/upload')) return json({ document: { id: 1 } })
      if (url.includes('/api/resume/review/stream')) return reviewResponse()
      return json({})
    }) as unknown as typeof fetch

    const { result } = renderHook(() => useResumePage())
    // user_id は副作用で入るので、反映を待つ
    await act(async () => {})
    act(() => {
      result.current.setSourceUrl('https://example.com/resume.pdf')
      result.current.setJobTitle('エンジニア')
    })
    await act(async () => {
      await result.current.handleUpload()
    })
    return result
  }

  it('complete も error も受け取らずに閉じたら中断として扱う', async () => {
    const result = await setup(() => sse({ type: 'chunk', text: '途中まで' }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewInterrupted).toBe(true)
    expect(result.current.review).toBeNull()
    expect(result.current.reviewLoading).toBe(false)
  })

  it('complete を受け取ったら中断にしない', async () => {
    const result = await setup(() =>
      sse({ type: 'chunk', text: 'a' }, { type: 'complete', review: { id: 1 }, items: [], annotated_available: true }),
    )
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewInterrupted).toBe(false)
    expect(result.current.review).not.toBeNull()
  })

  it('error を受け取ったら Backend が返した利用者向けの文言を出し、中断表示にはしない', async () => {
    const result = await setup(() => sse({ type: 'error', message: '履歴書からテキストを抽出できませんでした。PDF の画質や形式を確認してください' }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewError).toBe('履歴書からテキストを抽出できませんでした。PDF の画質や形式を確認してください')
    expect(result.current.reviewInterrupted).toBe(false)
  })

  it('error の文言が空や長すぎるときは固定文言にする', async () => {
    const result = await setup(() => sse({ type: 'error', message: 'x'.repeat(500) }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewError).toBe('レビューに失敗しました。時間をおいてもう一度お試しください。')
  })

  it('progress を受け取るたびに進み具合を更新し、範囲外の％は 0〜100 に収める', async () => {
    const result = await setup(() =>
      sse(
        { type: 'progress', stage: 0, percent: 5, message: '企業情報を確認しています' },
        { type: 'progress', stage: 2, percent: 50 },
        { type: 'progress', stage: 3, percent: 150 },
      ),
    )
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewProgress).toEqual({ stage: 3, percent: 100 })
  })

  const PARTIAL = {
    type: 'partial',
    review: { score: 90, item_scores_json: '{"specificity":5,"achievement":4}', summary: '先出しの総評' },
  }
  const EARLY = { score: 90, itemScoresJson: '{"specificity":5,"achievement":4}', summary: '先出しの総評' }

  it('partial を受け取ったら、complete の前にスコア・内訳・総評を保持する（SOCAIAGENT-1026）', async () => {
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => {
      release = r
    })
    const chunks = [new TextEncoder().encode(`data: ${JSON.stringify(PARTIAL)}\n\n`)]
    const result = await setup(
      () =>
        ({
          ok: true,
          body: {
            getReader: () => ({
              read: async () => {
                if (chunks.length) return { done: false, value: chunks.shift() }
                await gate
                return { done: true, value: undefined }
              },
              cancel: async () => undefined,
            }),
          },
        }) as unknown as Response,
    )
    let pending: Promise<void> = Promise.resolve()
    await act(async () => {
      pending = result.current.handleReview()
      await new Promise((r) => setTimeout(r, 0))
    })
    expect(result.current.earlyScore).toEqual(EARLY)
    expect(result.current.review).toBeNull()
    await act(async () => {
      release()
      await pending
    })
  })

  it('partial のあと complete を受け取ったら先出しを消し、最終結果を使う', async () => {
    const result = await setup(() => sse(PARTIAL, { type: 'complete', review: { id: 1, score: 90 }, items: [], annotated_available: true }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.earlyScore).toBeNull()
    expect(result.current.review).not.toBeNull()
  })

  it('partial のあと error を受け取ったら先出しを消し、エラー表示にする', async () => {
    const result = await setup(() => sse(PARTIAL, { type: 'error', message: 'レビューを作成できませんでした。時間をおいてもう一度お試しください。' }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.earlyScore).toBeNull()
    expect(result.current.reviewError).not.toBe('')
  })

  it('partial のあと complete も error も無く閉じたら先出しを消し、中断として扱う', async () => {
    const result = await setup(() => sse(PARTIAL))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.earlyScore).toBeNull()
    expect(result.current.reviewInterrupted).toBe(true)
  })

  it('partial が無い旧形式でも今までどおり complete で表示する', async () => {
    const result = await setup(() => sse({ type: 'complete', review: { id: 1 }, items: [], annotated_available: true }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.earlyScore).toBeNull()
    expect(result.current.review).not.toBeNull()
  })

  it('partial の score が数値でなければ無視する', async () => {
    const result = await setup(() => sse({ type: 'partial', review: { score: 'x', summary: 'a' } }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.earlyScore).toBeNull()
  })

  it('stage や percent が無い progress は無視する', async () => {
    const result = await setup(() => sse({ type: 'progress', stage: 1, percent: 30 }, { type: 'progress', message: '企業情報を確認しています' }))
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewProgress).toEqual({ stage: 1, percent: 30 })
  })

  it('前より小さい％や前の段階が届いても、進み具合を逆戻りさせない', async () => {
    const result = await setup(() =>
      sse({ type: 'progress', stage: 2, percent: 50 }, { type: 'progress', stage: 1, percent: 30 }, { type: 'progress', stage: 1.5, percent: 60 }),
    )
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewProgress).toEqual({ stage: 2, percent: 50 })
  })

  it('もう一度レビューを始めたら、前回の進み具合を消す', async () => {
    let first = true
    const result = await setup(() => {
      if (first) {
        first = false
        return sse({ type: 'progress', stage: 2, percent: 50 })
      }
      return sse({ type: 'chunk', text: 'x' })
    })
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewProgress).toEqual({ stage: 2, percent: 50 })
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewProgress).toBeNull()
  })

  it('再試行を始めたら中断表示を消す', async () => {
    let first = true
    const result = await setup(() => {
      if (first) {
        first = false
        return sse({ type: 'chunk', text: 'x' })
      }
      return sse({ type: 'complete', review: { id: 1 }, items: [], annotated_available: true })
    })
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewInterrupted).toBe(true)
    await act(async () => {
      await result.current.handleReview()
    })
    expect(result.current.reviewInterrupted).toBe(false)
    expect(result.current.review).not.toBeNull()
  })
})

describe('useResumePage 企業検索の古い応答', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('先に出した遅い検索の応答が後から届いても、新しい検索の結果を上書きしない', async () => {
    let releaseFirst: (res: unknown) => void = () => {}
    const first = new Promise((resolve) => {
      releaseFirst = resolve
    })
    const reply = (names: string[]) => ({ ok: true, json: async () => ({ companies: names.map((name, i) => ({ id: i + 1, name })) }) })
    global.fetch = jest.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('name=A')) return first
      return Promise.resolve(reply(['Bの会社']))
    }) as unknown as typeof fetch

    const { result } = renderHook(() => useResumePage())
    await act(async () => {})

    act(() => result.current.handleCompanyQueryChange('A'))
    let slow: Promise<void> = Promise.resolve()
    act(() => {
      slow = Promise.resolve(result.current.handleSearchCompanies(false))
    })

    act(() => result.current.handleCompanyQueryChange('B'))
    await act(async () => {
      await result.current.handleSearchCompanies(false)
    })
    expect(result.current.companyCandidates.map((c) => c.name)).toEqual(['Bの会社'])

    // 遅れて A の応答が届く
    await act(async () => {
      releaseFirst(reply(['Aの会社']))
      await slow
    })
    expect(result.current.companyCandidates.map((c) => c.name)).toEqual(['Bの会社'])
  })
})

describe('useResumePage ダウンロードとエラー文言 (SOCAIAGENT-805)', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  const json = (body: unknown) => ({ ok: true, json: async () => body }) as unknown as Response

  async function setupUploaded(onFetch: (url: string) => Response | Promise<Response>) {
    global.fetch = jest.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/resume/upload')) return json({ document: { id: 1 } })
      return onFetch(url)
    }) as unknown as typeof fetch

    const { result } = renderHook(() => useResumePage())
    await act(async () => {})
    act(() => {
      result.current.setSourceUrl('https://example.com/resume.pdf')
      result.current.setJobTitle('エンジニア')
    })
    await act(async () => {
      await result.current.handleUpload()
    })
    return result
  }

  it('書類が無いときのダウンロード失敗は結果画面の警告にし、レビュー失敗にはしない', async () => {
    const { result } = renderHook(() => useResumePage())
    await act(async () => {})

    act(() => {
      result.current.handleDownload()
    })

    expect(result.current.annotateError).toBe('書類が見つかりません。もう一度アップロードしてください')
    expect(result.current.reviewError).toBe('')
  })

  it('ダウンロード失敗は annotateError に入れ、reviewError は変えない', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/annotated')) {
        return { ok: false, text: async () => '{"error":"期限切れです"}' } as unknown as Response
      }
      return json({})
    })

    act(() => {
      result.current.handleDownload()
    })

    await waitFor(() => {
      expect(result.current.annotateError).toBe('期限切れです')
    })
    expect(result.current.reviewError).toBe('')
  })

  it('ダウンロード失敗で本文が空なら日本語の既定文言', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/annotated')) {
        return { ok: false, text: async () => '' } as unknown as Response
      }
      return json({})
    })

    act(() => {
      result.current.handleDownload()
    })

    await waitFor(() => {
      expect(result.current.annotateError).toBe('注釈つきPDFのダウンロードに失敗しました')
    })
    expect(result.current.reviewError).toBe('')
  })

  it('ダウンロードで通信が失敗したら固定文言', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/annotated')) {
        throw new TypeError('Failed to fetch')
      }
      return json({})
    })

    act(() => {
      result.current.handleDownload()
    })

    await waitFor(() => {
      expect(result.current.annotateError).toBe('注釈つきPDFのダウンロードに失敗しました')
    })
    expect(result.current.reviewError).toBe('')
  })

  it('レビューの 401 はログイン案内にする', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/review/stream')) {
        return { ok: false, status: 401, text: async () => '{"message":"forbidden"}' } as unknown as Response
      }
      return json({})
    })

    await act(async () => {
      await result.current.handleReview()
    })

    expect(result.current.reviewError).toBe('ログインの有効期限が切れました。再度ログインしてください。')
    expect(result.current.reviewError).not.toContain('forbidden')
  })

  it('レビューのその他の 4xx は英語の本文を出さず既定文言にする', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/review/stream')) {
        return { ok: false, status: 400, text: async () => '{"message":"user_id is required"}' } as unknown as Response
      }
      return json({})
    })

    await act(async () => {
      await result.current.handleReview()
    })

    expect(result.current.reviewError).toBe('レビューに失敗しました。時間をおいてもう一度お試しください。')
  })

  it('レビューの接続失敗は英語を出さない', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/review/stream')) {
        return { ok: false, status: 502, text: async () => '{"error":"Failed to connect to backend"}' } as unknown as Response
      }
      return json({})
    })

    await act(async () => {
      await result.current.handleReview()
    })

    expect(result.current.reviewError).toBe('レビューに失敗しました。時間をおいてもう一度お試しください。')
    expect(result.current.reviewError).not.toContain('Failed to connect')
  })

  it('レビューの通信断は固定文言', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/review/stream')) {
        throw new TypeError('Failed to fetch')
      }
      return json({})
    })

    await act(async () => {
      await result.current.handleReview()
    })

    expect(result.current.reviewError).toBe('レビューに失敗しました。時間をおいてもう一度お試しください。')
  })

  it('レビューの本文が空なら日本語の既定文言', async () => {
    const result = await setupUploaded((url) => {
      if (url.includes('/api/resume/review/stream')) {
        return { ok: false, text: async () => '' } as unknown as Response
      }
      return json({})
    })

    await act(async () => {
      await result.current.handleReview()
    })

    expect(result.current.reviewError).toBe('レビューに失敗しました。時間をおいてもう一度お試しください。')
  })
})
