import { NextRequest } from 'next/server'
import { proxyAdminBackend } from '@/lib/admin/backend-proxy'
import * as schools from '@/app/api/admin/schools/route'
import * as school from '@/app/api/admin/schools/[id]/route'

jest.mock('@/lib/admin/backend-proxy', () => ({
  ...jest.requireActual('@/lib/admin/backend-proxy'),
  proxyAdminBackend: jest.fn(),
}))

const adminHeaders = { 'X-Admin-Email': 'a@example.com', 'X-Admin-Token': 't' }

// SOCAIAGENT-984: 学校の一覧・登録・名前変更の admin プロキシ
describe('学校の一覧・登録・名前変更の admin プロキシ', () => {
  beforeEach(() => {
    jest.clearAllMocks()
    jest.mocked(proxyAdminBackend).mockResolvedValue({ status: 200, text: '{"schools":[],"total":0}' } as never)
  })

  it('GET /api/admin/schools はクエリ（organization_id など）をそのまま渡し、管理者ヘッダーを引き継ぐ', async () => {
    const req = new NextRequest('http://localhost/api/admin/schools?organization_id=7&limit=100', { headers: adminHeaders })
    const res = await schools.GET(req)
    const [method, path, options] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('GET')
    expect(path).toBe('/api/admin/schools?organization_id=7&limit=100')
    expect(options?.headers).toMatchObject(adminHeaders)
    expect(res.status).toBe(200)
  })

  it('POST /api/admin/schools は本文を転送し、Backend の 409 をそのまま返す', async () => {
    jest.mocked(proxyAdminBackend).mockResolvedValue({
      status: 409,
      text: '{"message":"この学園には同じ名前の学校がすでにあります"}',
    } as never)
    const req = new NextRequest('http://localhost/api/admin/schools', {
      method: 'POST',
      headers: adminHeaders,
      body: '{"organization_id":7,"name":"学校"}',
    })
    const res = await schools.POST(req)
    const [method, path, options] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('POST')
    expect(path).toBe('/api/admin/schools')
    expect(options?.body).toBe('{"organization_id":7,"name":"学校"}')
    expect(options?.headers).toMatchObject(adminHeaders)
    expect(res.status).toBe(409)
  })

  it('PUT /api/admin/schools/{id} は id をエンコードして本文を転送する', async () => {
    jest.mocked(proxyAdminBackend).mockResolvedValue({ status: 200, text: '{"id":3,"name":"新名"}' } as never)
    const req = new NextRequest('http://localhost/api/admin/schools/3', {
      method: 'PUT',
      headers: adminHeaders,
      body: '{"name":"新名"}',
    })
    const res = await school.PUT(req, { params: Promise.resolve({ id: '../3' }) })
    const [method, path, options] = jest.mocked(proxyAdminBackend).mock.calls[0]
    expect(method).toBe('PUT')
    expect(path).toBe('/api/admin/schools/..%2F3')
    expect(options?.body).toBe('{"name":"新名"}')
    expect(options?.headers).toMatchObject(adminHeaders)
    expect(res.status).toBe(200)
    await expect(res.json()).resolves.toEqual({ id: 3, name: '新名' })
  })

  it('Backend に接続できないときは 503 を返す', async () => {
    jest.mocked(proxyAdminBackend).mockRejectedValue(new Error('connect ECONNREFUSED'))
    const res = await schools.GET(new NextRequest('http://localhost/api/admin/schools', { headers: adminHeaders }))
    expect(res.status).toBe(503)
  })
})
