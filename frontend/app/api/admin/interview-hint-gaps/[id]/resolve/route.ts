import { NextRequest, NextResponse } from 'next/server'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

/** 面接傾向を出せなかった企業を対応済みにする。 */
export async function PATCH(request: NextRequest, { params }: { params: Promise<{ id: string }> }) {
  const { id } = await params
  if (!/^\d+$/.test(id)) {
    return NextResponse.json({ error: 'invalid id' }, { status: 400 })
  }
  const response = await fetch(`${BACKEND_URL}/api/admin/interview-hint-gaps/${encodeURIComponent(id)}/resolve`, {
    method: 'PATCH',
    headers: {
      'X-Admin-Email': request.headers.get('x-admin-email') || '',
      'X-Admin-Token': request.headers.get('x-admin-token') || '',
    },
  })
  if (response.status === 204) return new NextResponse(null, { status: 204 })
  const data: unknown = await response.json().catch(() => ({}))
  return NextResponse.json(data, { status: response.status })
}
