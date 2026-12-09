import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

// 予定の通知の設定（SOCAIAGENT-603）。対象は X-User-Token から Backend が決める。BE: GET/PUT /api/notification-settings
export async function GET(request: NextRequest) {
  try {
    const response = await fetch(`${BACKEND_URL}/api/notification-settings`, {
      headers: { ...extractUserAuthHeaders(request) },
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('[notification-settings] GET error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}

export async function PUT(request: NextRequest) {
  try {
    const body = await request.text()
    const response = await fetch(`${BACKEND_URL}/api/notification-settings`, {
      method: 'PUT',
      headers: {
        'Content-Type': 'application/json',
        ...extractUserAuthHeaders(request),
      },
      body,
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('[notification-settings] PUT error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
