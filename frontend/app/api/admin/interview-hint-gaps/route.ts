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
  try {
    const data: unknown = await response.json()
    return NextResponse.json(data, { status: response.status })
  } catch {
    // 読めない応答を空の一覧として見せない（対応が必要な企業を見落とすため）
    return NextResponse.json({ error: '一覧を読み取れませんでした' }, { status: 502 })
  }
}
