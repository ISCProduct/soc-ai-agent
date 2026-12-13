/**
 * @jest-environment jsdom
 */
import { companyStudentService } from '@/lib/company/students'

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: { getAuthHeaders: () => ({}) },
}))

function mockFetch(status: number, body: unknown) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  }) as unknown as typeof fetch
}

describe('companyStudentService のエラー理由（SOCAIAGENT-907）', () => {
  it('403 の理由（Echo の message）をそのまま投げる', async () => {
    mockFetch(403, { message: '企業の審査が完了するまで学生情報の閲覧とスカウト送信はできません' })
    await expect(companyStudentService.search({})).rejects.toThrow('企業の審査が完了するまで学生情報の閲覧とスカウト送信はできません')
  })

  it('API エラー形式（error）の理由も読む', async () => {
    mockFetch(400, { error: 'タグ名が不正です', code: 'VALIDATION_ERROR' })
    await expect(companyStudentService.search({})).rejects.toThrow('タグ名が不正です')
  })

  it('理由が無ければステータスつきの決まり文句にする', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 500,
      json: async () => {
        throw new Error('not json')
      },
    }) as unknown as typeof fetch
    await expect(companyStudentService.search({})).rejects.toThrow('リクエストに失敗しました（HTTP 500）')
  })

  it('審査前の一覧は restricted と仮名をそのまま返す', async () => {
    mockFetch(200, { restricted: true, total: 1, items: [{ user_id: 0, pseudonym: '学生 K7Q2M', tags: [] }] })
    const res = await companyStudentService.search({})
    expect(res.restricted).toBe(true)
    expect(res.items[0].pseudonym).toBe('学生 K7Q2M')
  })
})
