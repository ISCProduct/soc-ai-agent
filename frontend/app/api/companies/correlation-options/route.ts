import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

export async function GET(request: NextRequest) {
  try {
    const query = new URL(request.url).searchParams
    const params = new URLSearchParams({
      limit: query.get('limit') || '10',
      offset: query.get('offset') || '0',
    })
    const name = query.get('name')
    if (name) params.set('name', name)
    const response = await fetch(`${BACKEND_URL}/api/companies/correlation-options?${params}`, {
      method: 'GET',
      headers: { 'Content-Type': 'application/json' },
      cache: 'no-store',
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('Company correlation options proxy error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
