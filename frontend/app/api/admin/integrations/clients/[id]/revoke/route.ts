import { NextRequest } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

// 外部連携（API）の認証情報の停止（SOCAIAGENT-857）。担当外は Backend が 404 を返す
export async function POST(request: NextRequest, { params }: { params: Promise<{ id: string }> }) {
  const { id } = await params
  try {
    const result = await proxyAdminBackend(
      'POST',
      `/api/admin/integrations/clients/${encodeURIComponent(id)}/revoke`,
      {
        headers: adminProxyHeaders(request.headers),
        timeoutMs: 15_000,
      },
    )
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
