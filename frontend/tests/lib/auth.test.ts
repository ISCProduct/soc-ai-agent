/** @jest-environment jsdom */

import { TextDecoder, TextEncoder } from 'node:util'
import { authService, extractErrorMessage } from '@/lib/auth'

function jsonResponse(body: unknown): Response {
  return { json: async () => body } as Response
}

function createStorageMock(initial: Record<string, string> = {}): Storage {
  const store = new Map<string, string>(Object.entries(initial))
  return {
    get length() {
      return store.size
    },
    clear: () => store.clear(),
    getItem: (key: string) => store.get(key) ?? null,
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    removeItem: (key: string) => {
      store.delete(key)
    },
    setItem: (key: string, value: string) => {
      store.set(key, value)
    },
  }
}

describe('authService.getStoredUser の氏名補正', () => {
  beforeEach(() => {
    // 実際の UTF-8 デコーダーを使う。jsdom のグローバルには無い。
    Object.defineProperty(globalThis, 'TextDecoder', { value: TextDecoder, configurable: true })
  })

  afterEach(() => {
    sessionStorage.removeItem('user')
    Reflect.deleteProperty(globalThis, 'TextDecoder')
  })

  it.each([
    ['正常な日本語', '山田花子', '山田花子'],
    ['å を含む氏名', 'Håkan Exempel', 'Håkan Exempel'],
    ['å を含む氏名', 'Ståle Exempel', 'Ståle Exempel'],
    ['漢字と å を含む氏名', '髙橋 Håkan', '髙橋 Håkan'],
    ['漢字の下位バイトが UTF-8 の継続バイトに見える氏名', 'Hå亜京', 'Hå亜京'],
    ['Latin-1 として読んだ日本語の氏名', String.fromCharCode(...new TextEncoder().encode('山田花子')), '山田花子'],
    ['Latin-1 として読んだ外国籍の氏名', String.fromCharCode(...new TextEncoder().encode('François')), 'François'],
    ['途中で切れた UTF-8', 'å\u00B1', 'å\u00B1'],
  ])('%s を正しく表示する（入力 %s）', (_label, name, expected) => {
    sessionStorage.setItem('user', JSON.stringify({ user_id: 1, name }))

    expect(authService.getStoredUser()?.name).toBe(expected)
  })
})

describe('extractErrorMessage', () => {
  it('既知の英語エラーを日本語に変換する', async () => {
    const res = jsonResponse({ error: 'invalid email or password' })
    expect(await extractErrorMessage(res, 'fallback')).toBe(
      'メールアドレスまたはパスワードが正しくありません。',
    )
  })

  it('未知のエラーメッセージはフォールバックを返す(英語の生文字列をそのまま出さない)', async () => {
    const res = jsonResponse({ error: 'some unmapped backend error' })
    expect(await extractErrorMessage(res, 'フォールバック文言')).toBe('フォールバック文言')
  })

  it('429 は速度制限の文言を返す(トークンが無効とは言わない)', async () => {
    const res = { status: 429, json: async () => ({ message: 'Too Many Requests' }) } as unknown as Response
    expect(await extractErrorMessage(res, '無効または期限切れのトークンです。')).toBe(
      '試行回数の上限に達しました。しばらく時間をおいて再度お試しください。',
    )
  })

  it('JSONでないレスポンスはフォールバックを返す', async () => {
    const res = { json: async () => { throw new Error('not json') } } as unknown as Response
    expect(await extractErrorMessage(res, 'フォールバック文言')).toBe('フォールバック文言')
  })
})

describe('authService.logout', () => {
  beforeEach(() => {
    Object.defineProperty(window, 'sessionStorage', {
      value: createStorageMock({ user: 'u', token: 't', chatSessionId: 'sess-42' }),
      configurable: true,
    })
    Object.defineProperty(window, 'localStorage', {
      value: createStorageMock({
        user: 'u',
        token: 't',
        chat_cache_sess42: 'legacy-cache',
        chat_session_id: 'sess42',
        'chat_cache_sess-42': 'cache',
        currentSessionId: 'sess-history-99',
      }),
      configurable: true,
    })
    global.fetch = jest.fn().mockResolvedValue({ ok: true } as Response)
  })

  afterEach(() => {
    jest.restoreAllMocks()
  })

  it('稼働中のチャット機能が使うキー(chatSessionId/chat_cache_)もクリアする(#947)', () => {
    authService.logout()

    // 稼働中のチャット機能（useMuiChat）が使うキー
    expect(sessionStorage.getItem('chatSessionId')).toBeNull()
    expect(localStorage.getItem('chat_cache_sess-42')).toBeNull()
    // chat-history選択画面が一時的に載せる引き継ぎ用キーも消える(#947)
    expect(localStorage.getItem('currentSessionId')).toBeNull()

    // レガシーキーも引き続きクリアされる
    expect(localStorage.getItem('chat_cache_sess42')).toBeNull()
    expect(localStorage.getItem('chat_session_id')).toBeNull()

    // 認証情報も従来通りクリアされる
    expect(sessionStorage.getItem('user')).toBeNull()
    expect(localStorage.getItem('user')).toBeNull()
  })

  // Cookie の削除が終わる前に次のログインが済むと、遅れて届いた削除の応答が新しい Cookie を消す。
  // 呼び出し側が終わりを待てるようにする（SOCAIAGENT-845）
  it('Cookie の削除が終わってから解決する', async () => {
    let finish: (r: Response) => void = () => {}
    global.fetch = jest.fn(() => new Promise<Response>((resolve) => { finish = resolve })) as typeof fetch
    let done = false
    const pending = authService.logout().then(() => { done = true })
    await Promise.resolve()
    expect(done).toBe(false)
    finish({ ok: true } as Response)
    await pending
    expect(done).toBe(true)
    expect(global.fetch).toHaveBeenCalledWith('/api/auth/session', expect.objectContaining({ method: 'DELETE' }))
  })

  it('削除に失敗しても解決する（ログアウトの操作を止めない）', async () => {
    global.fetch = jest.fn().mockRejectedValue(new Error('down'))
    await expect(authService.logout()).resolves.toBeUndefined()
  })

  it('接続エラーで送れなかったチャットの文章も消す（共用 PC で次の利用者の入力欄に出さない。#2213 のレビュー）', () => {
    sessionStorage.setItem('chatUnsentDraft', JSON.stringify({ text: '前の学生の文章', userId: 1 }))

    authService.logout()

    expect(sessionStorage.getItem('chatUnsentDraft')).toBeNull()
  })
})

describe('authService.verifyRegistration', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  it('POST /api/auth/verify-registration に token を body で送る', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ email: 'a@example.com', token: 'tok' }),
    } as Response)

    const got = await authService.verifyRegistration('tok')
    expect(got.email).toBe('a@example.com')
    expect(global.fetch).toHaveBeenCalledWith(
      '/api/auth/verify-registration',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ token: 'tok' }),
      }),
    )
    const url = (global.fetch as jest.Mock).mock.calls[0][0] as string
    expect(url).not.toContain('tok')
  })
})
