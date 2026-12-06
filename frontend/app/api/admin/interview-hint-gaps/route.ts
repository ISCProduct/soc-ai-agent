import { NextRequest, NextResponse } from 'next/server'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

/** 面接練習で面接傾向を出せなかった企業の一覧（管理者が企業情報を取りに行くため）。 */
export async function GET(request: NextRequest) {
  const response = await fetch(`${BACKEND_URL}/api/admin/interview-hint-gaps`, {
    headers: {
      'X-Admin-Email': request.headers.get('x-admin-email') || '',
      'X-Admin-Token': request.headers.get('x-admin-token') || '',
    },
    cache: 'no-store',
  })
  const data: unknown = await response.json().catch(() => ({}))
  return NextResponse.json(data, { status: response.status })
}
