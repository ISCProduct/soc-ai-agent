import { NextRequest } from 'next/server'
import { GET, POST } from '@/app/api/applications/route'
import { PUT } from '@/app/api/applications/[id]/route'

const idParams = Promise.resolve({ id: '1' })

function jsonErrorResponse(): Response {
  return new Response(JSON.stringify({ error: 'xxx', code: 'VALIDATION_ERROR' }), { status: 400 })
}

describe('/api/applications', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  describe('GET', () => {
    function request(): NextRequest {
      return new NextRequest('http://localhost:3000/api/applications', {
        headers: { 'X-User-Token': 'user-jwt' },
      })
    }

    it('JSON エラーは error の文字列だけを返し、code は含めない', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(jsonErrorResponse())
      const response = await GET(request())

      expect(response.status).toBe(400)
      expect(await response.json()).toEqual({ error: 'xxx' })
    })

    it('平文の失敗はそのまま返す', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(new Response('boom', { status: 500 }))
      const response = await GET(request())

      expect(response.status).toBe(500)
      expect(await response.json()).toEqual({ error: 'boom' })
    })

    it('空本文の失敗は取得の既定文言を返す', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(new Response('', { status: 404 }))
      const response = await GET(request())

      expect(response.status).toBe(404)
      expect(await response.json()).toEqual({ error: '応募データの取得に失敗しました' })
    })
  })

  describe('POST', () => {
    function request(): NextRequest {
      return new NextRequest('http://localhost:3000/api/applications', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-User-Token': 'user-jwt' },
        body: JSON.stringify({ company_id: 1 }),
      })
    }

    it('JSON エラーは error の文字列だけを返し、code は含めない', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(jsonErrorResponse())
      const response = await POST(request())

      expect(response.status).toBe(400)
      expect(await response.json()).toEqual({ error: 'xxx' })
    })

    it('成功は 201 で本文を返す', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(
        new Response(JSON.stringify({ id: 1 }), { status: 201 }),
      )
      const response = await POST(request())

      expect(response.status).toBe(201)
      expect(await response.json()).toEqual({ id: 1 })
    })
  })
})

describe('/api/applications/[id]', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  describe('PUT', () => {
    function request(): NextRequest {
      return new NextRequest('http://localhost:3000/api/applications/1', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', 'X-User-Token': 'user-jwt' },
        body: JSON.stringify({ status: '内定' }),
      })
    }

    it('JSON エラーは error の文字列だけを返し、code は含めない', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(jsonErrorResponse())
      const response = await PUT(request(), { params: idParams })

      expect(response.status).toBe(400)
      expect(await response.json()).toEqual({ error: 'xxx' })
    })

    it('平文の失敗はそのまま返す', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(new Response('boom', { status: 500 }))
      const response = await PUT(request(), { params: idParams })

      expect(response.status).toBe(500)
      expect(await response.json()).toEqual({ error: 'boom' })
    })

    it('空本文の失敗は更新の既定文言を返す', async () => {
      jest.spyOn(global, 'fetch').mockResolvedValue(new Response('', { status: 404 }))
      const response = await PUT(request(), { params: idParams })

      expect(response.status).toBe(404)
      expect(await response.json()).toEqual({ error: 'ステータスの更新に失敗しました' })
    })
  })
})
