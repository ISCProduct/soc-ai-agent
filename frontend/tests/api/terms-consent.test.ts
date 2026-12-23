import { NextRequest } from 'next/server'
import { POST } from '@/app/api/terms/[action]/route'

describe('規約同意 BFF の本文制限', () => {
  const originalFetch = global.fetch
  const context = { params: Promise.resolve({ action: 'consent' }) }
  const url = 'http://localhost:3000/api/terms/consent'
  const headers = { 'Content-Type': 'application/json', Origin: 'http://localhost:3000' }

  afterEach(() => { global.fetch = originalFetch })

  it('Content-Length が上限を超える場合は Backend に送らない', async () => {
    global.fetch = jest.fn()
    const response = await POST(new NextRequest(url, {
      method: 'POST', headers: { ...headers, 'Content-Length': '4097' }, body: '{}',
    }), context)
    expect(response.status).toBe(413)
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('Content-Length がなくても実際の本文が上限を超えれば拒否する', async () => {
    global.fetch = jest.fn()
    const response = await POST(new NextRequest(url, {
      method: 'POST', headers, body: JSON.stringify({ padding: 'a'.repeat(4096) }),
    }), context)
    expect(response.status).toBe(413)
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('上限内の本文を変更せずに転送する', async () => {
    const fetchMock = jest.fn().mockResolvedValue(new Response(null, { status: 204 }))
    global.fetch = fetchMock
    const body = '{"terms_version":"2026-12-21","privacy_version":"2026-12-17"}'
    const response = await POST(new NextRequest(url, { method: 'POST', headers, body }), context)
    expect(response.status).toBe(204)
    expect(new TextDecoder().decode(fetchMock.mock.calls[0][1].body)).toBe(body)
  })
})
