import { NextRequest, NextResponse } from 'next/server'
import { extractUserAuthHeaders, termsConsentErrorResponse } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export async function POST(request: NextRequest) {
  try {
    const body = await request.json()
    const response = await fetch(`${BACKEND_URL}/api/chat/favorites/remove`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...extractUserAuthHeaders(request) },
      body: JSON.stringify(body),
    })
    const text = await response.text()
    if (!response.ok) {
      return termsConsentErrorResponse(response.status, text) ?? NextResponse.json(
        { error: text || 'Failed to remove favorite' },
        { status: response.status },
      )
    }
    let data: unknown
    try {
      data = JSON.parse(text)
    } catch {
      data = { ok: true }
    }
    return NextResponse.json(data)
  } catch (error) {
    console.error('[chat/favorites/remove] POST error:', error)
    return NextResponse.json({ error: 'Internal server error' }, { status: 500 })
  }
}
