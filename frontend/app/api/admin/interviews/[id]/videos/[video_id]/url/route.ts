import { NextRequest } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

export async function GET(request: NextRequest, { params }: { params: Promise<{ id: string; video_id: string }> }) {
  try {
    const { id, video_id: videoId } = await params
    const result = await proxyAdminBackend('GET', `/api/admin/interviews/${encodeURIComponent(id)}/videos/${encodeURIComponent(videoId)}/url`, {
      headers: adminProxyHeaders(request.headers),
      timeoutMs: 15_000,
    })
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
