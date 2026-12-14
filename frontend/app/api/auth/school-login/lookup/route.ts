import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse } from '@/lib/api-proxy'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'

// 学校のメールアドレスから、学校のアカウントでのログイン方式（Microsoft / SAML）を探す（SOCAIAGENT-985）。
// GET /api/auth/school-login/lookup?email=
export async function GET(request: NextRequest) {
  try {
    const email = request.nextUrl.searchParams.get('email') ?? ''
    const response = await fetch(`${SERVER_BACKEND_URL}/api/auth/school-login/lookup?email=${encodeURIComponent(email)}`, {
      cache: 'no-store',
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    return buildProxyNetworkErrorResponse(error, '学校を探せませんでした')
  }
}
