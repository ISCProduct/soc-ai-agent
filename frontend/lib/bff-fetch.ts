// backend を呼ぶ fetch に、BFF からの呼び出しであることを示す内部トークンを付ける (SOCAIAGENT-1106)。
//
// 本番の BFF は公開の api. を通って backend を呼ぶので、WAF からは全利用者の通信が BFF の出口 IP 1つに見える。
// WAF はこのトークンが一致する通信を、接続元 IP ごとのレート制限から外す(infra/terraform/environments/prod/waf.tf)。
// 付け忘れた Route Handler があるとその分だけ上限に数えられるため、呼び出し側ではなく fetch で一括して付ける。

const INTERNAL_TOKEN = 'X-Internal-Token'
const CLIENT_IP = 'X-Client-IP'

function originOf(input: RequestInfo | URL): string | null {
  try {
    return new URL(input instanceof Request ? input.url : input).origin
  } catch {
    return null // 相対パス
  }
}

export function withBffToken(baseFetch: typeof fetch, backendUrl: string, token: string): typeof fetch {
  const backendOrigin = new URL(backendUrl).origin
  const wrapped: typeof fetch = (input, init) => {
    if (originOf(input) !== backendOrigin) return baseFetch(input, init)
    const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined))
    if (headers.has(INTERNAL_TOKEN)) return baseFetch(input, init)
    // backend はトークンが一致すると X-Client-IP を信用する。clientIpHeaders を通っていない値は渡さない
    headers.delete(CLIENT_IP)
    headers.set(INTERNAL_TOKEN, token)
    return baseFetch(input, { ...init, headers })
  }
  return Object.assign(wrapped, baseFetch) // Next.js が fetch に付けた印を引き継ぐ
}

export function installBffToken(): void {
  const token = process.env.BFF_INTERNAL_TOKEN?.trim()
  const backendUrl = process.env.BACKEND_URL
  if (!token || !backendUrl) return
  globalThis.fetch = withBffToken(globalThis.fetch, backendUrl, token)
}
