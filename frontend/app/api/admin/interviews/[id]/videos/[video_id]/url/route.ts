import { NextRequest } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

// Backend のルートは GET /api/admin/interviews/videos/:video_id/url（セッション id を含まない）。
// 認可は Backend が動画の持ち主の学校で判定する（SOCAIAGENT-916）。
export async function GET(request: NextRequest, { params }: { params: Promise<{ id: string; video_id: string }> }) {
  try {
    const { video_id: videoId } = await params
    const download = request.nextUrl.searchParams.get('download') === '1' ? '?download=1' : ''
    const result = await proxyAdminBackend('GET', `/api/admin/interviews/videos/${encodeURIComponent(videoId)}/url${download}`, {
      headers: adminProxyHeaders(request.headers),
      timeoutMs: 15_000,
    })
    return jsonFromProxyResult(result)
  } catch (err) {
    return proxyErrorResponse(err)
  }
}
