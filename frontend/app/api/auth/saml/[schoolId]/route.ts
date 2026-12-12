import { NextRequest, NextResponse } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse } from '@/lib/api-proxy'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'

// 学校の URL から来たとき、その学校で学校のアカウントでのログインを使えるか（SOCAIAGENT-858）。
// GET /api/auth/saml/:schoolId
export async function GET(_request: NextRequest, { params }: { params: Promise<{ schoolId: string }> }) {
  const { schoolId } = await params
  if (!/^[1-9][0-9]{0,9}$/.test(schoolId)) {
    return NextResponse.json({ error: 'not found' }, { status: 404 })
  }
  try {
    const response = await fetch(`${SERVER_BACKEND_URL}/api/auth/saml/${schoolId}`, { cache: 'no-store' })
    return buildProxyJsonResponse(response)
  } catch (error) {
    return buildProxyNetworkErrorResponse(error, '学校の設定を読み込めませんでした')
  }
}
