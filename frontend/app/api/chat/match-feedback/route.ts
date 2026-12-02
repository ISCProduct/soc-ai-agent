import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

// 推薦への「合う／合わない」（SOCAIAGENT-756）。BE: POST /api/chat/match-feedback
export async function POST(request: NextRequest) {
  try {
    const body = await request.text()
    const response = await fetch(`${BACKEND_URL}/api/chat/match-feedback`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...extractUserAuthHeaders(request),
      },
      body,
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('[chat/match-feedback] POST error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
