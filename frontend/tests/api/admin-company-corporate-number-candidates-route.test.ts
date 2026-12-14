import { NextRequest } from 'next/server'
import { proxyAdminBackend } from '@/lib/admin/backend-proxy'
import { GET } from '@/app/api/admin/companies/[id]/corporate-number-candidates/route'

jest.mock('@/lib/admin/backend-proxy', () => ({
  ...jest.requireActual('@/lib/admin/backend-proxy'),
  proxyAdminBackend: jest.fn(),
}))

const params = (id: string) => ({ params: Promise.resolve({ id }) })

function req(): NextRequest {
  return new NextRequest('http://localhost:3000/api/admin/companies/10/corporate-number-candidates', {
    headers: { 'X-Admin-Email': 'admin@example.com', 'X-Admin-Token': 'admin-token' },
  })
}

function mockBackend(status: number, body: unknown) {
  jest.mocked(proxyAdminBackend).mockResolvedValue({ status, text: JSON.stringify(body) } as never)
  return jest.mocked(proxyAdminBackend)
}

describe('GET /api/admin/companies/[id]/corporate-number-candidates', () => {
  beforeEach(() => jest.clearAllMocks())

  it('管理者ヘッダーを付けて Backend の候補 API へ転送し、結果を返す', async () => {
    const fetchMock = mockBackend(200, { candidates: [{ corporate_number: '1234567890123', name: '合成株式会社' }] })
    const res = await GET(req(), params('10'))
    const [method, path, opts] = fetchMock.mock.calls[0]
    expect(method).toBe('GET')
    expect(path).toBe('/api/admin/companies/10/corporate-number-candidates')
    expect(opts?.headers).toMatchObject({ 'X-Admin-Email': 'admin@example.com', 'X-Admin-Token': 'admin-token' })
    expect(res.status).toBe(200)
    await expect(res.json()).resolves.toEqual({ candidates: [{ corporate_number: '1234567890123', name: '合成株式会社' }] })
  })

  it('API 未設定の 503 をそのまま返す（画面が未設定メッセージを出し分ける）', async () => {
    mockBackend(503, { error: '法人番号 API が未設定です' })
    const res = await GET(req(), params('10'))
    expect(res.status).toBe(503)
  })

  it('不正な ID は Backend を呼ばず 400', async () => {
    const fetchMock = mockBackend(200, {})
    const res = await GET(req(), params('abc'))
    expect(res.status).toBe(400)
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
