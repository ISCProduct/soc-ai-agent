import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

// 企業詳細の公開求人一覧（SOCAIAGENT-757）。BE: GET /api/companies/:id/job-positions
export async function GET(
  request: NextRequest,
  { params }: { params: Promise<{ id: string }> },
) {
  try {
    const { id } = await params
    const response = await fetch(`${BACKEND_URL}/api/companies/${encodeURIComponent(id)}/job-positions`, {
      method: 'GET',
      headers: {
        'Content-Type': 'application/json',
        ...extractUserAuthHeaders(request),
      },
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('[companies/job-positions] GET error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
