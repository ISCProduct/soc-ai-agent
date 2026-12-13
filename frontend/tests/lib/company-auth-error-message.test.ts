/** @jest-environment jsdom */

import { companyAuthService } from '@/lib/company/auth'

// 企業ポータルのログイン・招待受諾・パスワード再設定で、失敗の理由を区別して見せる (SOCAIAGENT-913)。
// 未登録とパスワード違いは同じ文言にし、アカウントの有無を漏らさない。

function respond(status: number, body: unknown) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  }) as unknown as typeof fetch
}

function failNetwork() {
  global.fetch = jest.fn().mockRejectedValue(new TypeError('Failed to fetch')) as unknown as typeof fetch
}

const login = () => companyAuthService.login('hr@example.com', 'pw')
const accept = () => companyAuthService.acceptInvite('tok', 'password123')
const reset = () => companyAuthService.resetPassword('tok', 'password123')
const register = () =>
  companyAuthService.register({ companyName: '株式会社テスト', name: '担当', email: 'hr@example.com', password: 'password123' })

async function messageOf(call: () => Promise<unknown>): Promise<string> {
  try {
    await call()
  } catch (e) {
    return e instanceof Error ? e.message : String(e)
  }
  throw new Error('失敗しなかった')
}

describe('企業認証の失敗理由の文言', () => {
  it('ログインの 401 はパスワード違いの文言で、英語の生メッセージを出さない', async () => {
    respond(401, { error: 'invalid email or password', code: 'UNAUTHORIZED' })
    const msg = await messageOf(login)
    expect(msg).toBe('メールアドレスまたはパスワードが正しくありません。')
    expect(msg).not.toMatch(/invalid/i)
  })

  it('無効化されたアカウント(403 FORBIDDEN)は無効化と伝える', async () => {
    respond(403, { error: 'このアカウントは無効化されています', code: 'FORBIDDEN' })
    expect(await messageOf(login)).toContain('無効化')
  })

  it('画面側の送信元チェック(403、code なし)は無効化と取り違えない', async () => {
    respond(403, { error: 'invalid request' })
    const msg = await messageOf(login)
    expect(msg).not.toContain('無効化')
    expect(msg).not.toMatch(/invalid/i)
  })

  it.each([
    ['ログイン', login],
    ['招待の受諾', accept],
    ['パスワード再設定', reset],
  ])('%s: 429 は試行回数の制限と伝える', async (_n, call) => {
    respond(429, { error: 'Too Many Requests: お試し回数の上限に達しました。', code: 'TOO_MANY_REQUESTS' })
    expect(await messageOf(call)).toContain('試行回数の上限')
  })

  it('503 は設定値(COMPANY_USER_SECRET)を出さずに一時的に使えないと伝える', async () => {
    respond(503, {
      error: '企業ポータルの認証設定（COMPANY_USER_SECRET）が未設定です。管理者に連絡してください',
      code: 'SERVICE_UNAVAILABLE',
    })
    const msg = await messageOf(login)
    expect(msg).toContain('利用できません')
    expect(msg).not.toContain('COMPANY_USER_SECRET')
  })

  it('500 は内部の詳細を出さずにサーバー側の不具合と伝える', async () => {
    respond(500, { error: 'Internal Server Error', code: 'INTERNAL_ERROR', detail: 'dial tcp 10.0.0.5:3306' })
    const msg = await messageOf(reset)
    expect(msg).toContain('サーバー側でエラー')
    expect(msg).not.toContain('10.0.0.5')
  })

  it.each([
    ['ログイン', login],
    ['招待の受諾', accept],
    ['パスワード再設定', reset],
  ])('%s: 通信エラーは通信状態の確認を促す', async (_n, call) => {
    failNetwork()
    expect(await messageOf(call)).toContain('通信状態')
  })

  it.each([
    ['招待の受諾', accept, '招待リンクの有効期限が切れています'],
    ['招待の受諾', accept, '招待リンクが無効です'],
    ['パスワード再設定', reset, 'パスワード再設定リンクの有効期限が切れています'],
    ['パスワード再設定', reset, 'パスワード再設定リンクが無効です'],
  ])('%s: 400 の日本語の理由をそのまま出す (%#)', async (_n, call, reason) => {
    respond(400, { error: reason, code: 'VALIDATION_ERROR' })
    expect(await messageOf(call)).toContain(reason)
  })

  // Backend の mapCompanyAuthError が返す、画面に出してよい理由（VALIDATION_ERROR）
  it.each([
    ['招待の受諾', accept, 'この招待はすでに受諾済みです'],
    ['招待の受諾', accept, 'パスワードは8文字以上で入力してください'],
    ['パスワード再設定', reset, 'パスワードは72バイト以内（半角72文字、全角はおよそ24文字）で入力してください'],
    ['企業登録', register, '企業名が長すぎます'],
  ])('%s: 400 の正当な理由は引き続き出す (%#)', async (_n, call, reason) => {
    respond(400, { error: reason, code: 'VALIDATION_ERROR' })
    expect(await messageOf(call)).toBe(reason)
  })

  it.each([
    ['code が VALIDATION_ERROR でない', { error: '招待リンクが無効です', code: 'BAD_REQUEST' }],
    ['code がない', { error: '招待リンクが無効です' }],
    ['コロンを含む（内部のエラー連結）', { error: '保存に失敗しました: dial tcp 10.0.0.5:3306', code: 'VALIDATION_ERROR' }],
    ['改行を含む', { error: '招待リンクが無効です\n詳細', code: 'VALIDATION_ERROR' }],
    ['長すぎる', { error: 'あ'.repeat(121), code: 'VALIDATION_ERROR' }],
  ])('400 でも %s ときは本文を出さず決まった文言にする', async (_n, body) => {
    respond(400, body)
    expect(await messageOf(accept)).toBe('招待の受諾に失敗しました。招待メールのリンクから開き直してください。')
  })

  it('503 の文言はログイン以外（招待の受諾）でも自然な中立の文言にする', async () => {
    respond(503, { error: 'x', code: 'SERVICE_UNAVAILABLE' })
    const msg = await messageOf(accept)
    expect(msg).toBe('現在この機能を利用できません。時間をおいて再度お試しください。')
  })

  it('成功応答が JSON でない(HTML の 200 など)ときは、英語の生メッセージでなく画面ごとの文言にする', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => {
        throw new SyntaxError("Unexpected token '<', \"<!DOCTYPE \"... is not valid JSON")
      },
    }) as unknown as typeof fetch
    expect(await messageOf(login)).toBe('ログインに失敗しました。時間をおいて再度お試しください。')
  })

  it('企業登録: 503 は設定値(COMPANY_USER_SECRET)を出さない', async () => {
    respond(503, {
      error: '企業ポータルの認証設定（COMPANY_USER_SECRET）が未設定です。管理者に連絡してください',
      code: 'SERVICE_UNAVAILABLE',
    })
    const msg = await messageOf(register)
    expect(msg).toContain('利用できません')
    expect(msg).not.toContain('COMPANY_USER_SECRET')
  })

  it('企業登録: 500 の detail を出さない', async () => {
    respond(500, { error: '保存に失敗しました', code: 'INTERNAL_ERROR', detail: 'dial tcp 10.0.0.5:3306' })
    const msg = await messageOf(register)
    expect(msg).toContain('サーバー側でエラー')
    expect(msg).not.toContain('10.0.0.5')
  })

  it('企業登録: 409(既に登録済み)はログインか別のメールアドレスを案内する', async () => {
    respond(409, { error: 'このメールアドレスは既に登録されています', code: 'CONFLICT' })
    expect(await messageOf(register)).toBe(
      'このメールアドレスは既に登録されています。ログインするか、別のメールアドレスを使ってください。',
    )
  })

  it('400 でも英語の生メッセージは出さず、決まった文言にする', async () => {
    respond(400, { error: 'Invalid request body', code: 'VALIDATION_ERROR' })
    const msg = await messageOf(accept)
    expect(msg).not.toMatch(/invalid/i)
    expect(msg).toContain('招待の受諾に失敗しました')
  })
})
