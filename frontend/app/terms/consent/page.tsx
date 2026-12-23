import { TermsConsentPageContent } from './page-content'
import { termsReturnPath, type TermsPortal } from '@/lib/terms'

export default async function TermsConsentPage({ searchParams }: {
  searchParams: Promise<{ portal?: string; returnTo?: string }>
}) {
  const params = await searchParams
  const portal: TermsPortal = params.portal === 'company' ? 'company' : 'student'
  return <TermsConsentPageContent portal={portal} returnPath={termsReturnPath(params.returnTo ?? null, portal)} />
}
