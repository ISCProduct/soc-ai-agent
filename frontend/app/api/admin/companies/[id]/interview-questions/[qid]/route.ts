import { NextRequest, NextResponse } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

export async function PUT(request: NextRequest, { params }: { params: Promise<{ id: string; qid: string }> }) {
  try {
    const { id, qid } = await params
    const result = await proxyAdminBackend('PUT', `/api/admin/companies/${encodeURIComponent(id)}/interview-questions/${encodeURIComponent(qid)}`, {
      headers: adminProxyHeaders(request.headers),
      body: await request.text(),
      timeoutMs: 15_000,
    })
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}

export async function DELETE(request: NextRequest, { params }: { params: Promise<{ id: string; qid: string }> }) {
  try {
    const { id, qid } = await params
    const result = await proxyAdminBackend('DELETE', `/api/admin/companies/${encodeURIComponent(id)}/interview-questions/${encodeURIComponent(qid)}`, {
      headers: adminProxyHeaders(request.headers),
      timeoutMs: 15_000,
    })
    if (result.status === 204) return new NextResponse(null, { status: 204 })
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
