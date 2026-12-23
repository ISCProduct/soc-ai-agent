import { TermsConsentRequiredError, termsConsentPath, termsPagePortal } from '@/lib/terms'
import { isTermsConsentRequired } from '@/lib/user-facing-error'

/** 学生・企業の API が再同意を要求した場合の共通処理。 */
export function withTermsConsentRedirect(fetcher: typeof fetch, location: Pick<Location, 'href' | 'replace'>): typeof fetch {
  let redirectingFrom: string | undefined
  return async (input, init) => {
    const from = new URL(location.href)
    const response = await fetcher(input, init)
    if (response.status !== 403) return response

    const target = new URL(input instanceof Request ? input.url : String(input), from)
    if (target.origin !== from.origin || !target.pathname.startsWith('/api/')) return response
    const portal = termsPagePortal(from.pathname)
    const apiPortal = /^\/api\/company-(?:portal|auth)(?:\/|$)/.test(target.pathname) ? 'company' : 'student'
    if (!portal || portal !== apiPortal) return response

    const body: unknown = await response.clone().json().catch(() => null)
    if (!isTermsConsentRequired(response.status, body)) return response

    // 画面を移動した後に届いた応答で別の画面を上書きしない。
    if (location.href === from.href && redirectingFrom !== from.href) {
      redirectingFrom = from.href
      location.replace(termsConsentPath(from.pathname + from.search, portal))
    }
    throw new TermsConsentRequiredError(true)
  }
}
