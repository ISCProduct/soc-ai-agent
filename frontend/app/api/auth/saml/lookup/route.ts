import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse } from '@/lib/api-proxy'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'

// メールアドレスのドメインから、学校のアカウントでログインできる学校を探す（SOCAIAGENT-858）。
// GET /api/auth/saml/lookup?email=
export async function GET(request: NextRequest) {
  try {
    const email = request.nextUrl.searchParams.get('email') ?? ''
    const response = await fetch(`${SERVER_BACKEND_URL}/api/auth/saml/lookup?email=${encodeURIComponent(email)}`, {
      cache: 'no-store',
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    return buildProxyNetworkErrorResponse(error, '学校を探せませんでした')
  }
}
