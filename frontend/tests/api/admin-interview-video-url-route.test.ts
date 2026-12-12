import { NextRequest } from 'next/server'
import { proxyAdminBackend } from '@/lib/admin/backend-proxy'
import { GET } from '@/app/api/admin/interviews/[id]/videos/[video_id]/url/route'

jest.mock('@/lib/admin/backend-proxy', () => ({
  ...jest.requireActual('@/lib/admin/backend-proxy'),
  proxyAdminBackend: jest.fn(),
}))

// SOCAIAGENT-916: 署名付き URL の応答はキャッシュさせない。
test('録画 URL の中継応答に Cache-Control: no-store を付ける（成功・Backend 接続失敗とも）', async () => {
  const params = { params: Promise.resolve({ id: '5', video_id: '1' }) }
  const req = () => new NextRequest('http://localhost/api/admin/interviews/5/videos/1/url')

  jest.mocked(proxyAdminBackend).mockResolvedValueOnce({ status: 200, text: '{"url":"https://s3.example/a"}' } as never)
  const ok = await GET(req(), params)
  expect(ok.status).toBe(200)
  expect(ok.headers.get('Cache-Control')).toBe('no-store')

  jest.mocked(proxyAdminBackend).mockRejectedValueOnce(new Error('connect ECONNREFUSED'))
  const ng = await GET(req(), params)
  expect(ng.status).toBe(503)
  expect(ng.headers.get('Cache-Control')).toBe('no-store')
})
