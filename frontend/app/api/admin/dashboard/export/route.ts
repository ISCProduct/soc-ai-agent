import { NextRequest, NextResponse } from 'next/server'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url)
  const schoolId = searchParams.get('school_id')
  const qs = schoolId ? `?school_id=${encodeURIComponent(schoolId)}` : ''
  const res = await fetch(`${BACKEND_URL}/api/admin/dashboard/export/csv${qs}`, {
    headers: {
      'X-Admin-Email': request.headers.get('x-admin-email') || '',
      'X-Admin-Token': request.headers.get('x-admin-token') || '',
    },
  })
  if (!res.ok) {
    // ステータスとエラーメッセージ(413 の絞り込み案内など)を画面へそのまま伝える
    return new NextResponse(await res.text(), {
      status: res.status,
      headers: { 'Content-Type': res.headers.get('Content-Type') ?? 'application/json' },
    })
  }
  const csv = await res.text()
  return new NextResponse(csv, {
    status: 200,
    headers: {
      'Content-Type': 'text/csv; charset=utf-8',
      'Content-Disposition': 'attachment; filename="user_scores.csv"',
    },
  })
}
