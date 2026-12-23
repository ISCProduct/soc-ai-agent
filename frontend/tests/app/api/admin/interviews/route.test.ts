import { NextRequest } from 'next/server'
import { GET } from '@/app/api/admin/interviews/route'

// SOCAIAGENT-1014: 氏名検索の q を Backend へ渡す（渡さないと検索が効かない）。
describe('/api/admin/interviews', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('q・page・limit・school_id を Backend へ転送する', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => '{"sessions":[],"total":0}',
    } as Response)
    await GET(
      new NextRequest('http://localhost/api/admin/interviews?page=2&limit=10&school_id=3&q=%E5%B1%B1%E7%94%B0', {
        headers: { 'x-admin-email': 'a@example.com', 'x-admin-token': 't' },
      }),
    )
    const url = new URL((global.fetch as jest.Mock).mock.calls[0][0])
    expect(url.searchParams.get('q')).toBe('山田')
    expect(url.searchParams.get('page')).toBe('2')
    expect(url.searchParams.get('limit')).toBe('10')
    expect(url.searchParams.get('school_id')).toBe('3')
  })
})
