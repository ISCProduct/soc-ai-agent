import { NextRequest } from 'next/server'
import { proxyAdminBackend } from '@/lib/admin/backend-proxy'
import * as clients from '@/app/api/admin/integrations/clients/route'
import * as revoke from '@/app/api/admin/integrations/clients/[id]/revoke/route'

jest.mock('@/lib/admin/backend-proxy', () => ({
  ...jest.requireActual('@/lib/admin/backend-proxy'),
  proxyAdminBackend: jest.fn(),
}))

const adminHeaders = { 'X-Admin-Email': 'a@example.com', 'X-Admin-Token': 't' }

describe('外部連携（API）の認証情報の admin プロキシ（SOCAIAGENT-857）', () => {
  beforeEach(() => {
    jest.clearAllMocks()
    jest.mocked(proxyAdminBackend).mockResolvedValue({ status: 200, text: '{"clients":[]}' } as never)
  })

  it('一覧は管理者ヘッダーを引き継いで転送し、school_id をエンコードする', async () => {
    const req = new NextRequest('http://localhost/api/admin/integrations/clients?school_id=1%262', { headers: adminHeaders })
    const res = await clients.GET(req)
    const [method, path, options] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('GET')
    expect(path).toBe('/api/admin/integrations/clients?school_id=1%262')
    expect(options?.headers).toMatchObject({ 'X-Admin-Email': 'a@example.com', 'X-Admin-Token': 't' })
    expect(res.status).toBe(200)
  })

  it('発行の応答はキャッシュさせない', async () => {
    jest.mocked(proxyAdminBackend).mockResolvedValue({ status: 201, text: '{"client":{},"client_secret":"x"}' } as never)
    const req = new NextRequest('http://localhost/api/admin/integrations/clients', { method: 'POST', headers: adminHeaders, body: '{"school_id":1}' })
    const res = await clients.POST(req)
    const [method, , options] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('POST')
    expect(options?.body).toBe('{"school_id":1}')
    expect(res.status).toBe(201)
    expect(res.headers.get('Cache-Control')).toBe('no-store')
  })

  it('停止は id をエンコードして転送し、Backend の 404 をそのまま返す', async () => {
    jest.mocked(proxyAdminBackend).mockResolvedValue({ status: 404, text: '{"error":"integration client not found"}' } as never)
    const req = new NextRequest('http://localhost/api/admin/integrations/clients/1/revoke', { method: 'POST', headers: adminHeaders })
    const res = await revoke.POST(req, { params: Promise.resolve({ id: '../2' }) })
    const [method, path] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('POST')
    expect(path).toBe('/api/admin/integrations/clients/..%2F2/revoke')
    expect(res.status).toBe(404)
  })
})
