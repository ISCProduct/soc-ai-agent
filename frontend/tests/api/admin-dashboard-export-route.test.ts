import { NextRequest } from 'next/server'
import { GET } from '@/app/api/admin/dashboard/export/route'

// SOCAIAGENT-736: バックエンドの失敗ステータスとメッセージを潰さずに画面へ返す
describe('GET /api/admin/dashboard/export', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  it.each([413, 500])('バックエンドの %i をステータスと本文を保ったまま返す', async (status) => {
    const body = JSON.stringify({ error: 'backend message', code: 'X' })
    jest.spyOn(global, 'fetch').mockResolvedValue(
      new Response(body, { status, headers: { 'Content-Type': 'application/json' } }),
    )
    const response = await GET(new NextRequest('http://localhost:3000/api/admin/dashboard/export'))

    expect(response.status).toBe(status)
    expect(response.headers.get('Content-Type')).toContain('application/json')
    expect(await response.text()).toBe(body)
  })
})
