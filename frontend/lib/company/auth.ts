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

/** Backend の企業認証エラーを、画面に出せる日本語メッセージへ変換する */
async function readCompanyAuthError(res: Response, fallback: string): Promise<string> {
  try {
    const body = (await res.json()) as {
      message?: string
      error?: string
      code?: string
      detail?: string
    }
    const raw = (body.message ?? body.error ?? '').trim()
    const detail = (body.detail ?? '').trim()

    if (res.status === 409 || body.code === 'CONFLICT') {
      return 'このメールアドレスは既に登録されています。ログインするか、別のメールアドレスを使ってください。'
    }
    if (res.status === 429 || body.code === 'TOO_MANY_REQUESTS') {
      return '短時間に何度も試行されたため制限されています。しばらく時間をおいて再度お試しください。'
    }
    if (res.status === 503 || body.code === 'SERVICE_UNAVAILABLE') {
      return raw || '現在アカウント作成を利用できません。時間をおいて再度お試しください。'
    }
    if (res.status >= 500) {
      return raw && raw !== 'Internal Server Error'
        ? `${raw}${detail ? `（${detail}）` : ''}`
        : 'サーバー側でエラーが発生しました。時間をおいて再度お試しください。'
    }
    if (raw) {
      return detail ? `${raw}（${detail}）` : raw
    }
  } catch {
    // JSON でない場合はステータスから案内する
  }
  if (res.status >= 500) {
    return 'サーバー側でエラーが発生しました。時間をおいて再度お試しください。'
  }
  return fallback
}

const NETWORK_ERROR_MESSAGE = 'サーバーに接続できませんでした。通信状態を確認して、もう一度お試しください。'
const JAPANESE_TEXT = /[\u3040-\u30ff\u4e00-\u9fff]/

/**
 * ログイン・招待の受諾・パスワード再設定の失敗を、理由ごとの日本語にする (SOCAIAGENT-913)。
 * 未登録とパスワード違いは Backend がどちらも 401 を返すので、同じ文言になる（アカウントの有無を漏らさない）。
 * 5xx は設定値や接続先を含みうるので Backend の文言を出さない。4xx は日本語の理由（リンクの期限切れなど）だけ出す。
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
  if (res.status === 503) {
    return '現在ログイン機能を利用できません。時間をおいて再度お試しください。解決しない場合は管理者に連絡してください。'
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
  const raw = (body.error ?? '').trim()
  if (res.status === 400 && JAPANESE_TEXT.test(raw)) {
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
  const data = (await res.json()) as CompanyAuthResponse
  persistCompanyAuth(data)
  return data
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

  logout() {
    getSessionStorage()?.removeItem(COMPANY_AUTH_USER_KEY)
    // httpOnly Cookieを削除（Backend側でリフレッシュトークンも失効させる）
    fetch('/api/company-auth/session', { method: 'DELETE' }).catch(() => {})
  },

  async login(email: string, password: string): Promise<CompanyAuthResponse> {
    return postCompanyAuth('login', { email, password }, 'ログインに失敗しました。時間をおいて再度お試しください。')
  },

  async register(input: {
    companyName: string
    name: string
    email: string
    password: string
  }): Promise<CompanyAuthResponse> {
    let res: Response
    try {
      res = await fetch('/api/company-auth/register', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          company_name: input.companyName,
          name: input.name,
          email: input.email,
          password: input.password,
        }),
      })
    } catch {
      throw new Error('サーバーに接続できませんでした。通信状態を確認して、もう一度お試しください。')
    }

    if (!res.ok) {
      throw new Error(await readCompanyAuthError(res, 'アカウントの作成に失敗しました'))
    }
    const data = (await res.json()) as CompanyAuthResponse
    persistCompanyAuth(data)
    return data
  },

  async acceptInvite(token: string, password: string, name?: string): Promise<CompanyAuthResponse> {
    return postCompanyAuth('accept-invite', { token, password, name }, '招待の受諾に失敗しました。招待メールのリンクから開き直してください。')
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
    const res = await fetch('/api/company-auth/me', {
      headers: this.getAuthHeaders(),
    })
    if (!res.ok) {
      throw new Error('セッションの取得に失敗しました')
    }
    const data = (await res.json()) as CompanyAuthResponse
    persistCompanyAuth(data)
    return data
  },
}
