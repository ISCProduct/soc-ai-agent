import { NextRequest, NextResponse } from 'next/server'
import {
  adminProxyHeaders,
  jsonFromProxyResult,
  proxyAdminBackend,
  proxyErrorResponse,
} from '@/lib/admin/backend-proxy'

export const dynamic = 'force-dynamic'

// 署名付き URL はブラウザや中間キャッシュに残さない（Backend の no-store は中継で落ちるため、ここで付け直す）。
function noStore(res: NextResponse): NextResponse {
  res.headers.set('Cache-Control', 'no-store')
  return res
}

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
    return noStore(jsonFromProxyResult(result))
  } catch (err) {
    return noStore(proxyErrorResponse(err))
  }
}
