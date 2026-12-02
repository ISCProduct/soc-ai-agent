import { NextRequest } from 'next/server'
import { GET } from '@/app/api/companies/[id]/job-positions/route'

describe('GET /api/companies/[id]/job-positions', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })

  it('Backend の企業求人一覧へプロキシする', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers({ 'content-type': 'application/json' }),
      text: async () => '{"positions":[{"id":1,"title":"エンジニア"}]}',
    } as Response)

    const request = new NextRequest('http://localhost/api/companies/42/job-positions')
    const response = await GET(request, { params: Promise.resolve({ id: '42' }) })

    expect(response.status).toBe(200)
    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringMatching(/\/api\/companies\/42\/job-positions$/),
      expect.objectContaining({ method: 'GET' }),
    )
    await expect(response.json()).resolves.toEqual({
      positions: [{ id: 1, title: 'エンジニア' }],
    })
  })
})
