import { NextRequest } from 'next/server'
import {
  proxyAdminBackend,
  jsonFromProxyResult,
  proxyErrorResponse,
  adminProxyHeaders,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

// 法人番号の候補検索（国税庁 API）。Backend の 503（API 未設定）などをそのまま画面へ返す（SOCAIAGENT-827）。
export async function GET(
  request: NextRequest,
  { params }: { params: Promise<{ id: string }> },
) {
  const { id } = await params
  const n = Number(id)
  if (!Number.isInteger(n) || n <= 0) {
    return Response.json({ error: 'invalid company id' }, { status: 400 })
  }
  try {
    const result = await proxyAdminBackend(
      'GET',
      `/api/admin/companies/${encodeURIComponent(id)}/corporate-number-candidates`,
      { headers: adminProxyHeaders(request.headers), timeoutMs: 20_000 },
    )
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
