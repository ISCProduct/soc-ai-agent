// 学園マルチテナント: <学園slug>.shukatsu-ai.jp のサブドメインラベルを抽出する。
// apex/www/api/stg/api-stg 等の非テナント用ホスト名は undefined を返す。
const NON_TENANT_HOSTS = new Set(['shukatsu-ai', 'www', 'api', 'stg', 'api-stg', 'admin', 'localhost'])

export function extractTenantSlug(host: string): string | undefined {
  const hostname = host.split(':')[0]
  const labels = hostname.split('.')
  if (labels.length < 2) return undefined

  const label = labels[0]
  if (NON_TENANT_HOSTS.has(label)) return undefined
  return label
}

// admin.shukatsu-ai.jp からのアクセスかどうか(管理画面サブドメイン)。
// 完全一致のみ許可する(admin.example.com や admin.foo.shukatsu-ai.jp、
// administrator.shukatsu-ai.jp のような紛らわしいホストを誤って管理画面扱いしないため)。
export function isAdminHost(host: string): boolean {
  return host.split(':')[0] === 'admin.shukatsu-ai.jp'
}

// OAuth 開始ルートの URL。学園サブドメインからは tenant を付ける（戻り先を同じ学園にし、
// ホスト限定の照合値 Cookie が届くようにするため。SOCAIAGENT-683）。
export function oauthStartUrl(provider: 'google' | 'github', host: string): string {
  const slug = extractTenantSlug(host)
  const tenantParam = slug ? `&tenant=${encodeURIComponent(slug)}` : ''
  return `/api/auth/oauth/start?provider=${provider}${tenantParam}`
}

// 学校の SAML ログインの開始ルートの URL（SOCAIAGENT-858）。test=true はテストログイン（属性の確認だけ）。
export function samlStartUrl(schoolId: number, host: string, test = false): string {
  const slug = extractTenantSlug(host)
  const tenantParam = slug ? `&tenant=${encodeURIComponent(slug)}` : ''
  return `/api/auth/oauth/start?provider=saml&school=${schoolId}${tenantParam}${test ? '&test=1' : ''}`
}

// 学校の Microsoft（Entra ID）でのログインの開始ルートの URL（SOCAIAGENT-985）。
// 入力したアドレスを渡し、Backend が学園を確かめて Entra のサインイン画面へアドレス入りで送る。
export function microsoftStartUrl(email: string, host: string): string {
  const slug = extractTenantSlug(host)
  const tenantParam = slug ? `&tenant=${encodeURIComponent(slug)}` : ''
  return `/api/auth/oauth/start?provider=microsoft&email=${encodeURIComponent(email)}${tenantParam}`
}
