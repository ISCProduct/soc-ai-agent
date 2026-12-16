import { NextRequest } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

// 外部連携（API）の認証情報の一覧（SOCAIAGENT-857）。担当校の判定は Backend が行う
export async function GET(request: NextRequest) {
  try {
    const schoolID = request.nextUrl.searchParams.get('school_id')
    const path = schoolID !== null
      ? `/api/admin/integrations/clients?school_id=${encodeURIComponent(schoolID)}`
      : '/api/admin/integrations/clients'
    const result = await proxyAdminBackend('GET', path, {
      headers: adminProxyHeaders(request.headers),
      timeoutMs: 15_000,
    })
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}

// 発行。応答に秘密の値（一度だけ表示）が入るので、キャッシュさせない
export async function POST(request: NextRequest) {
  try {
    const result = await proxyAdminBackend('POST', '/api/admin/integrations/clients', {
      headers: adminProxyHeaders(request.headers),
      body: await request.text(),
      timeoutMs: 15_000,
    })
    const res = jsonFromProxyResult(result)
    res.headers.set('Cache-Control', 'no-store')
    return res
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
