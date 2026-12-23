import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'

export async function loadTermsResource(resource: 'current' | 'document'): Promise<Record<string, unknown> | null> {
  try {
    const response = await fetch(`${SERVER_BACKEND_URL}/api/terms/${resource}`, {
      cache: 'no-store',
      signal: AbortSignal.timeout(5_000),
    })
    if (!response.ok) return null
    return await response.json()
  } catch {
    return null
  }
}
