import { NextRequest, NextResponse } from 'next/server'
import { extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || process.env.NEXT_PUBLIC_BACKEND_URL || 'http://localhost:8080'

/** 面接傾向が出ないまま面接を始めた企業を、管理画面の一覧に載せる（ログイン必須）。 */
export async function POST(request: NextRequest) {
  const body: unknown = await request.json().catch(() => null)
  if (typeof body !== 'object' || body === null || typeof (body as { company_name?: unknown }).company_name !== 'string') {
    return NextResponse.json({ error: '企業名が不正です' }, { status: 400 })
  }
  const { company_name: companyName, position } = body as { company_name: string; position?: unknown }
  const response = await fetch(`${BACKEND_URL.replace(/\/$/, '')}/api/companies/interview-hints/missing`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...extractUserAuthHeaders(request) },
    body: JSON.stringify({ company_name: companyName, position: typeof position === 'string' ? position : '' }),
    signal: AbortSignal.timeout(10000),
  })
  if (response.status === 204) return new NextResponse(null, { status: 204 })
  const data: unknown = await response.json().catch(() => ({}))
  return NextResponse.json(data, { status: response.status })
}
