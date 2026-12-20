import { adminFetchJson, adminPermissionErrorOptions, toAdminErrorMessage } from '@/lib/admin/fetch'
import { FetchTimeoutError } from '@/lib/fetch-timeout'
import { GATEWAY_USER_MESSAGE, UserFacingApiError } from '@/lib/user-facing-error'

const originalFetch = global.fetch

/** fetchWithTimeout が呼ぶ fetch を差し替える */
function mockResponse(status: number, body: string) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    text: async () => body,
  })
}

describe('adminFetchJson (#1066)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('成功時はパース済みのJSONを返す', async () => {
    mockResponse(200, JSON.stringify({ users: [{ id: 1 }], total: 1 }))

    const data = await adminFetchJson<{ users: { id: number }[]; total: number }>(
      '/api/admin/users',
      undefined,
      '取得に失敗しました',
    )

    expect(data.total).toBe(1)
    expect(data.users[0].id).toBe(1)
  })

  it('204のように本文が空でも例外にせずundefinedを返す', async () => {
    mockResponse(204, '')

    await expect(adminFetchJson('/api/admin/users/1', { method: 'DELETE' }, '削除に失敗しました'))
      .resolves.toBeUndefined()
  })

  it('通信自体が失敗した場合はrejectする', async () => {
    global.fetch = jest.fn().mockRejectedValue(new TypeError('Failed to fetch'))

    await expect(adminFetchJson('/api/admin/users', undefined, '取得に失敗しました')).rejects.toThrow()
  })

  it('サーバーがerror文言を返した場合はそれを優先する', async () => {
    mockResponse(400, JSON.stringify({ error: '自分自身の権限は変更できません' }))

    await expect(
      adminFetchJson('/api/admin/users/1', { method: 'PUT' }, '権限更新に失敗しました'),
    ).rejects.toThrow('自分自身の権限は変更できません')
  })

  it('サーバーがerror文言を返さない場合はfallbackMessageを出す', async () => {
    mockResponse(400, '')

    await expect(
      adminFetchJson('/api/admin/users/1', { method: 'PUT' }, '権限更新に失敗しました'),
    ).rejects.toThrow('権限更新に失敗しました')
  })

  it('502はゲートウェイ文言にする（fallbackMessageより優先）', async () => {
    mockResponse(502, '')

    await expect(
      adminFetchJson('/api/admin/users', undefined, 'ユーザー一覧の取得に失敗しました'),
    ).rejects.toThrow(GATEWAY_USER_MESSAGE)
  })

  it('ALBのHTMLエラーページを画面に出さない', async () => {
    mockResponse(503, '<html><head><title>503 Service Temporarily Unavailable</title></head></html>')

    await expect(
      adminFetchJson('/api/admin/users', undefined, 'ユーザー一覧の取得に失敗しました'),
    ).rejects.toThrow(GATEWAY_USER_MESSAGE)
  })

  it('本文がHTMLならステータスが5xx以外でもゲートウェイ文言にする', async () => {
    mockResponse(404, '<!doctype html><html><body>Not Found</body></html>')

    await expect(
      adminFetchJson('/api/admin/users', undefined, 'ユーザー一覧の取得に失敗しました'),
    ).rejects.toThrow(GATEWAY_USER_MESSAGE)
  })

  it('失敗時はstatusを持つUserFacingApiErrorを投げる', async () => {
    mockResponse(403, JSON.stringify({ error: '権限がありません' }))

    await expect(
      adminFetchJson('/api/admin/users/1', { method: 'DELETE' }, '削除に失敗しました'),
    ).rejects.toBeInstanceOf(UserFacingApiError)
  })
})

describe('toAdminErrorMessage (#1066)', () => {
  it('UserFacingApiErrorはメッセージをそのまま使う', () => {
    expect(toAdminErrorMessage(new UserFacingApiError('権限更新に失敗しました', 400)))
      .toBe('権限更新に失敗しました')
  })

  it('FetchTimeoutErrorはメッセージをそのまま使う', () => {
    expect(toAdminErrorMessage(new FetchTimeoutError()))
      .toBe('通信がタイムアウトしました。再試行してください。')
  })

  it('401のUserFacingApiErrorはサーバー文言や指定文言より再ログイン案内を優先する', () => {
    expect(toAdminErrorMessage(new UserFacingApiError('認証に失敗しました', 401), {
      ...adminPermissionErrorOptions('操作に失敗しました', '閲覧する権限がありません。'),
      byStatus: { 401: '操作に失敗しました' },
    })).toBe('ログインの有効期限が切れました。再度ログインしてください。')
  })

  it('未知の例外は英語を出さず日本語の既定文言にする', () => {
    const message = toAdminErrorMessage(new TypeError('Failed to fetch'))

    expect(message).not.toContain('Failed to fetch')
    expect(message).toBe('通信エラーが発生しました。しばらくしてから再試行してください。')
  })

  it('Error以外が投げられても日本語の既定文言にする', () => {
    expect(toAdminErrorMessage('boom')).toBe('通信エラーが発生しました。しばらくしてから再試行してください。')
  })
})

describe('toAdminErrorMessage のオプション (SOCAIAGENT-927 / SOCAIAGENT-928)', () => {
  const opts = { fallback: '企業情報の取得に失敗しました', byStatus: { 403: 'この企業情報を見る権限がありません。' } }

  it('byStatus に該当するステータスでサーバー文言が英語なら byStatus を出す', () => {
    expect(toAdminErrorMessage(new UserFacingApiError('forbidden', 403), opts))
      .toBe('この企業情報を見る権限がありません。')
  })

  it('byStatus に該当するステータスでもサーバー文言が日本語ならそのまま出す（トークン期限切れの 403 等）', () => {
    const message = '管理者トークンの有効期限が切れました。再ログインしてください。'
    expect(toAdminErrorMessage(new UserFacingApiError(message, 403), opts)).toBe(message)
  })

  it('adminFetchJson が投げた英語・空の 403 は byStatus、日本語の 403 はサーバー文言になる', async () => {
    try {
      mockResponse(403, JSON.stringify({ error: 'forbidden' }))
      const en = await adminFetchJson('/api/admin/companies/1', undefined, '取得に失敗しました').catch((e: unknown) => e)
      expect(toAdminErrorMessage(en, opts)).toBe('この企業情報を見る権限がありません。')

      // 本文が空なら fallbackMessage（日本語）で埋まるが、サーバーの理由ではないので byStatus を出す
      mockResponse(403, '')
      const empty = await adminFetchJson('/api/admin/companies/1', undefined, '取得に失敗しました').catch((e: unknown) => e)
      expect(toAdminErrorMessage(empty, opts)).toBe('この企業情報を見る権限がありません。')

      mockResponse(403, JSON.stringify({ error: '管理者トークンの有効期限が切れました。再ログインしてください。' }))
      const ja = await adminFetchJson('/api/admin/companies/1', undefined, '取得に失敗しました').catch((e: unknown) => e)
      expect(toAdminErrorMessage(ja, opts)).toBe('管理者トークンの有効期限が切れました。再ログインしてください。')
    } finally {
      global.fetch = originalFetch
    }
  })

  it('5xxの内部情報はUserFacingApiErrorからも画面に出さない', () => {
    expect(toAdminErrorMessage(new UserFacingApiError('接続先 internal.example:8080', 500), opts))
      .toBe(opts.fallback)
  })

  it('原因を特定できない例外は fallback を出す', () => {
    expect(toAdminErrorMessage(new TypeError('Failed to fetch'), opts)).toBe('企業情報の取得に失敗しました')
  })

  it('FetchTimeoutError は fallback より自身の文言を優先する', () => {
    expect(toAdminErrorMessage(new FetchTimeoutError(), opts)).toBe('通信がタイムアウトしました。再試行してください。')
  })
})

describe('管理APIのエラー種別と表示文言', () => {
  const fallback = '取得に失敗しました'
  const opts = adminPermissionErrorOptions(fallback, '閲覧する権限がありません。')
  const sessionExpired = 'ログインの有効期限が切れました。再度ログインしてください。'

  afterEach(() => {
    global.fetch = originalFetch
  })

  it.each([
    [401, JSON.stringify({ error: 'Unauthorized' }), sessionExpired],
    [401, JSON.stringify({ error: '認証に失敗しました' }), sessionExpired],
    [401, '<!DOCTYPE html><html><body>Unauthorized</body></html>', GATEWAY_USER_MESSAGE],
    [403, '<!DOCTYPE html><html><body>Forbidden</body></html>', GATEWAY_USER_MESSAGE],
    [403, '<!-- upstream --><BODY class="error">Forbidden</BODY>', GATEWAY_USER_MESSAGE],
    [403, JSON.stringify({ error: '<h1>Forbidden</h1>' }), GATEWAY_USER_MESSAGE],
    [403, JSON.stringify({ error: 'Forbidden' }), '閲覧する権限がありません。担当の管理者に確認してください。'],
    [403, JSON.stringify({ error: 'Forbidden', message: '担当校が異なります' }), '担当校が異なります'],
    [403, JSON.stringify({ error: '担当校が異なります', message: '閲覧できません' }), '担当校が異なります'],
    [404, JSON.stringify({ error: 'Question not found' }), fallback],
    [404, JSON.stringify({ error: 'Question not found', message: '質問が見つかりません。' }), '質問が見つかりません。'],
    [500, JSON.stringify({ error: '接続先 internal.example:8080 に接続できません' }), fallback],
    [501, JSON.stringify({ message: '処理失敗: internal.example:8080' }), fallback],
    [502, JSON.stringify({ error: '接続先 internal.example:8080' }), GATEWAY_USER_MESSAGE],
    [503, JSON.stringify({ error: '接続先 internal.example:8080' }), GATEWAY_USER_MESSAGE],
    [504, JSON.stringify({ error: '接続先 internal.example:8080' }), GATEWAY_USER_MESSAGE],
  ])('HTTP %i の本文 %s から画面に出す文言を選ぶ', async (status, body, message) => {
    mockResponse(status, body)
    const error = await adminFetchJson('/api/admin/example', undefined, fallback).catch((e: unknown) => e)
    expect(error).toMatchObject({ status })
    expect(toAdminErrorMessage(error, opts)).toBe(message)
  })

  it('日本語の理由がない4xxはステータス別の案内を画面の既定文言より優先する', async () => {
    mockResponse(404, JSON.stringify({ error: 'Question not found' }))
    const notFound = '面接質問が見つかりません。'
    const error = await adminFetchJson('/api/admin/example', { method: 'DELETE' }, fallback)
      .catch((e: unknown) => e)

    expect(toAdminErrorMessage(error, { ...opts, byStatus: { 404: notFound } })).toBe(notFound)
  })
})

describe('adminFetchJson のタイムアウト指定 (SOCAIAGENT-927)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.useRealTimers()
  })

  /** 中断されるまで応答しない fetch */
  function mockHangingFetch() {
    global.fetch = jest.fn().mockImplementation((_input: unknown, init?: RequestInit) => new Promise((_resolve, reject) => {
      init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
    }))
  }

  it('timeoutMs を渡すと一覧用の15秒では打ち切らず、指定時間で打ち切る', async () => {
    jest.useFakeTimers()
    mockHangingFetch()
    let settled = false
    const promise = adminFetchJson('/api/admin/graduate-employments', { method: 'POST' }, '登録に失敗しました', 60_000)
    promise.catch(() => {}).finally(() => { settled = true })

    await jest.advanceTimersByTimeAsync(15_001)
    expect(settled).toBe(false)

    await jest.advanceTimersByTimeAsync(45_000)
    await expect(promise).rejects.toBeInstanceOf(FetchTimeoutError)
  })

  it('ヘッダー受信後に本文の受信が止まっても、既定の15秒で打ち切る', async () => {
    jest.useFakeTimers()
    // ヘッダーは返すが、本文は中断されるまで届かない
    global.fetch = jest.fn().mockImplementation((_input: unknown, init?: RequestInit) => Promise.resolve({
      ok: true,
      status: 200,
      text: () => new Promise((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
      }),
    }))
    const promise = adminFetchJson('/api/admin/companies/names', undefined, '取得に失敗しました')
    promise.catch(() => {})

    await jest.advanceTimersByTimeAsync(15_001)
    await expect(promise).rejects.toBeInstanceOf(FetchTimeoutError)
  })
})
