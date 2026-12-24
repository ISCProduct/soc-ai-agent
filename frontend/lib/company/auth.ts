import { TermsConsentRequiredError, TermsVersionError, type TermsVersions } from '@/lib/terms'

const COMPANY_AUTH_USER_KEY = 'company_user'

function getSessionStorage(): Storage | null {
  if (typeof window === 'undefined') return null
  return window.sessionStorage
}

export interface CompanyUser {
  company_user_id: number
  company_id: number
  email: string
  name: string
  role: 'owner' | 'member'
}

export interface CompanyAuthResponse extends CompanyUser {
  // ログイン系の Route Handler は Cookie を張ってトークンを取り除くので、通常は届かない
  token?: string
  refresh_token?: string
}

const FETCH_ME_RETRY_MESSAGE = 'ログイン状態を確認できませんでした。時間をおいて、ページを再読み込みしてください。'

/** fetchMe が !res.ok のとき投げる。status で認証切れ（401/403）か一時的な失敗かを判定する */
export class CompanyAuthHttpError extends Error {
  readonly status: number
  constructor(status: number) {
    super(isAuthStatus(status) ? 'セッションの有効期限が切れました' : FETCH_ME_RETRY_MESSAGE)
    this.name = 'CompanyAuthHttpError'
    this.status = status
  }
}

// /me の 403 は Backend の EchoCompanyAuth がアカウント無効化のときだけ返す。再ログインさせるべき状態なので認証切れ扱い
function isAuthStatus(status: number): boolean {
  return status === 401 || status === 403
}

/** 401/403 のときだけ true。通信失敗・5xx・その他は false（ログアウトしない） */
export function isCompanyAuthExpired(e: unknown): boolean {
  return e instanceof CompanyAuthHttpError && isAuthStatus(e.status)
}

function persistCompanyAuth(data: CompanyAuthResponse) {
  const session = getSessionStorage()
  if (!session) return
  session.setItem(COMPANY_AUTH_USER_KEY, JSON.stringify({
    company_user_id: data.company_user_id,
    company_id: data.company_id,
    email: data.email,
    name: data.name,
    role: data.role,
  }))

  // ログイン系の Route Handler がすでに httpOnly Cookie を張り、トークンを返さない（SOCAIAGENT-683）。
  // トークンが届いたとき（古い Route Handler からの応答）だけ Cookie にする。
  if (!data.token) return
  fetch('/api/company-auth/session', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      companyUserId: data.company_user_id,
      companyUserToken: data.token,
      companyRefreshToken: data.refresh_token,
    }),
  }).catch(() => {})
}

// Backendと同じパスワード要件（8文字以上） (#1196)
export const COMPANY_PASSWORD_MIN_LENGTH = 8

/**
 * 新パスワードと確認用入力を検証し、問題があればエラーメッセージを返す（無ければ null）。
 * 表示ロジックを持たない純関数なので単体テストしやすい (#1196)
 */
export function validateNewPassword(password: string, confirmPassword: string): string | null {
  if (password.length < COMPANY_PASSWORD_MIN_LENGTH) {
    return `パスワードは${COMPANY_PASSWORD_MIN_LENGTH}文字以上で入力してください。`
  }
  if (password !== confirmPassword) {
    return 'パスワードが一致しません。'
  }
  return null
}

/** 招待リンクが無効・期限切れで受諾できなかった。画面は再送の依頼などの次の行動を添える (SOCAIAGENT-1058) */
export class InviteLinkError extends Error {}

const NETWORK_ERROR_MESSAGE = 'サーバーに接続できませんでした。通信状態を確認して、もう一度お試しください。'
const JAPANESE_TEXT = /[\u3040-\u30ff\u4e00-\u9fff]/
// 400 の本文を画面に出す上限。Backend の理由（期限切れ・無効・パスワード長など）はこれより短い
const MAX_REASON_LENGTH = 120

/**
 * ログイン・企業登録・招待の受諾・パスワード再設定の失敗を、理由ごとの日本語にする (SOCAIAGENT-913)。
 * 未登録とパスワード違いは Backend がどちらも 401 を返すので、同じ文言になる（アカウントの有無を漏らさない）。
 * 5xx は設定値や接続先を含みうるので Backend の文言を出さない。本文を出すのは 400 の VALIDATION_ERROR で、
 * 日本語の、内部エラーの連結（`:`）や改行を含まない短い理由（リンクの期限切れ・パスワード長など）だけ。
 */
async function companyAuthFailureMessage(res: Response, fallback: string): Promise<string> {
  let body: { error?: string; code?: string } = {}
  try {
    body = (await res.json()) as { error?: string; code?: string }
  } catch {
    // JSON でなければステータスだけで判断する
  }
  if (res.status === 429) {
    return '試行回数の上限に達しました。しばらく時間をおいて再度お試しください。'
  }
  if (res.status === 400 && body.code === 'TERMS_VERSIONS_REQUIRED') throw new TermsVersionError()
  if (res.status === 503) {
    return '現在この機能を利用できません。時間をおいて再度お試しください。'
  }
  if (res.status >= 500) {
    return 'サーバー側でエラーが発生しました。時間をおいて再度お試しください。'
  }
  if (res.status === 401) {
    return 'メールアドレスまたはパスワードが正しくありません。'
  }
  // 画面側の送信元チェックも 403 を返すので、Backend の FORBIDDEN のときだけ無効化と伝える
  if (res.status === 403 && body.code === 'FORBIDDEN') {
    return 'このアカウントは無効化されています。企業の管理者に連絡してください。'
  }
  // 企業登録で既に使われているメールアドレス
  if (res.status === 409) {
    return 'このメールアドレスは既に登録されています。ログインするか、別のメールアドレスを使ってください。'
  }
  const raw = (body.error ?? '').trim()
  if (
    res.status === 400 &&
    body.code === 'VALIDATION_ERROR' &&
    JAPANESE_TEXT.test(raw) &&
    raw.length <= MAX_REASON_LENGTH &&
    !/[:\r\n]/.test(raw)
  ) {
    return raw
  }
  return fallback
}

/** 企業認証の POST。通信エラーと失敗応答は、画面にそのまま出せる日本語の Error にする */
async function postCompanyAuth(path: string, payload: unknown, fallback: string): Promise<CompanyAuthResponse> {
  let res: Response
  try {
    res = await fetch(`/api/company-auth/${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    })
  } catch {
    throw new Error(NETWORK_ERROR_MESSAGE)
  }
  if (!res.ok) {
    throw new Error(await companyAuthFailureMessage(res, fallback))
  }
  // HTML の 200 や sessionStorage の例外（容量超過など）の英語の生メッセージを画面に出さない
  try {
    const data = (await res.json()) as CompanyAuthResponse
    persistCompanyAuth(data)
    return data
  } catch {
    throw new Error(fallback)
  }
}

export const companyAuthService = {
  getStoredUser(): CompanyUser | null {
    const raw = getSessionStorage()?.getItem(COMPANY_AUTH_USER_KEY)
    if (!raw) return null
    try {
      return JSON.parse(raw) as CompanyUser
    } catch {
      return null
    }
  },

  // 企業APIリクエスト用のヘッダー。X-Company-User-Token は middleware が httpOnly Cookie から付ける
  // （SOCAIAGENT-683）ので、画面からは何も付けない。
  getAuthHeaders(): Record<string, string> {
    return {}
  },

  logout(reportFailure = false): Promise<void> {
    getSessionStorage()?.removeItem(COMPANY_AUTH_USER_KEY)
    // httpOnly Cookieを削除（Backend側でリフレッシュトークンも失効させる）
    return fetch('/api/company-auth/session', { method: 'DELETE', signal: AbortSignal.timeout(5_000) }).then(
      (response) => {
        if (reportFailure && !response.ok) throw new Error('ログアウトできませんでした。')
      },
      (error: unknown) => {
        if (reportFailure) throw error
      },
    )
  },

  async login(email: string, password: string): Promise<CompanyAuthResponse> {
    return postCompanyAuth('login', { email, password }, 'ログインに失敗しました。時間をおいて再度お試しください。')
  },

  async register(input: {
    companyName: string
    name: string
    email: string
    password: string
    termsVersions?: TermsVersions
  }): Promise<CompanyAuthResponse> {
    return postCompanyAuth(
      'register',
      {
        company_name: input.companyName,
        name: input.name,
        email: input.email,
        password: input.password,
        ...input.termsVersions,
      },
      'アカウントの作成に失敗しました。時間をおいて再度お試しください。',
    )
  },

  async acceptInvite(token: string, password: string, name?: string, termsVersions?: TermsVersions): Promise<CompanyAuthResponse> {
    try {
      return await postCompanyAuth('accept-invite', { token, password, name, ...termsVersions }, '招待の受諾に失敗しました。招待メールのリンクから開き直してください。')
    } catch (err) {
      // Backend は無効・期限切れを同じコードで返すので、理由の文言で見分けて種類を分ける (SOCAIAGENT-1058)
      if (err instanceof Error && err.message.startsWith('招待リンク')) throw new InviteLinkError(err.message)
      throw err
    }
  },

  // パスワード再設定メールを要求する。アカウントの存在有無を漏らさないため
  // Backendは常に200を返す。レート制限(429)などの失敗時のみ例外を投げる (#1196)
  async requestPasswordReset(email: string): Promise<void> {
    const res = await fetch('/api/company-auth/forgot-password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email }),
    })
    if (!res.ok) {
      throw new Error(
        res.status === 429
          ? '送信回数の上限に達しました。しばらく時間をおいて再度お試しください。'
          : 'メールの送信に失敗しました。時間をおいて再度お試しください。'
      )
    }
  },

  // パスワードを再設定する。成功するとAcceptInviteと同じ認証情報が返るためログイン状態にする (#1196)
  async resetPassword(token: string, password: string): Promise<CompanyAuthResponse> {
    return postCompanyAuth('reset-password', { token, password }, 'パスワードの再設定に失敗しました。再設定メールのリンクから開き直してください。')
  },

  async fetchMe(): Promise<CompanyAuthResponse> {
    let res: Response
    try {
      res = await fetch('/api/company-auth/me', {
        headers: this.getAuthHeaders(),
      })
    } catch {
      throw new Error(FETCH_ME_RETRY_MESSAGE)
    }
    // 401/403 だけが認証切れ。5xx・通信失敗はログアウトさせず、再試行できるエラーにする (SOCAIAGENT-1016)
    if (!res.ok) {
      if (res.status === 403) {
        const body: { code?: string } | null = await res.json().catch(() => null)
        if (body?.code === 'TERMS_CONSENT_REQUIRED') throw new TermsConsentRequiredError()
      }
      throw new CompanyAuthHttpError(res.status)
    }
    const data = (await res.json()) as CompanyAuthResponse
    persistCompanyAuth(data)
    return data
  },
}
