/** @jest-environment node */
import { NextRequest } from 'next/server'
import { proxyAdminBackend } from '@/lib/admin/backend-proxy'
import { GET as dashboardUsers } from '@/app/api/admin/dashboard/users/route'
import { GET as dashboardSessions } from '@/app/api/admin/dashboard/users/[id]/sessions/route'
import { GET as vectorStatus } from '@/app/api/admin/vector/status/route'
import * as usersId from '@/app/api/admin/users/[id]/route'
import * as questions from '@/app/api/admin/companies/[id]/interview-questions/route'
import * as question from '@/app/api/admin/companies/[id]/interview-questions/[qid]/route'
import { POST as generate } from '@/app/api/admin/companies/[id]/interview-questions/generate/route'
import { GET as videos } from '@/app/api/admin/interviews/[id]/videos/route'
import { GET as videoUrl } from '@/app/api/admin/interviews/[id]/videos/[video_id]/url/route'

jest.mock('@/lib/admin/backend-proxy', () => ({
  ...jest.requireActual('@/lib/admin/backend-proxy'),
  proxyAdminBackend: jest.fn(),
}))
const proxy = jest.mocked(proxyAdminBackend)
beforeEach(() => proxy.mockReset())

const headers = { 'x-admin-email': 'a@example.com', 'x-admin-token': 't' }
const req = (method = 'GET', body?: string) => new NextRequest('http://localhost/x', { method, headers, body })
const p = { params: Promise.resolve({ id: '1', qid: '2', video_id: '3' }) }

const cases: [string, () => Promise<Response>][] = [
  ['dashboard/users', () => dashboardUsers(req())],
  ['dashboard/users/[id]/sessions', () => dashboardSessions(req(), p)],
  ['vector/status', () => vectorStatus(req())],
  ['users/[id] PUT', () => usersId.PUT(req('PUT', '{}'), p)],
  ['users/[id] DELETE', () => usersId.DELETE(req('DELETE'), p)],
  ['interview-questions GET', () => questions.GET(req(), p)],
  ['interview-questions POST', () => questions.POST(req('POST', '{}'), p)],
  ['interview-questions/[qid] PUT', () => question.PUT(req('PUT', '{}'), p)],
  ['interview-questions/[qid] DELETE', () => question.DELETE(req('DELETE'), p)],
  ['interview-questions/generate', () => generate(req('POST'), p)],
  ['videos', () => videos(req(), p)],
  ['videos/[video_id]/url', () => videoUrl(req(), p)],
]

describe.each(cases)('%s', (_n, call) => {
  it('Backend 不達で JSON 本文つきの 503 を返す', async () => {
    proxy.mockRejectedValue(Object.assign(new Error('connect ECONNREFUSED'), { code: 'ECONNREFUSED' }))
    const res = await call()
    expect(res.status).toBe(503)
    expect(typeof (await res.json()).error).toBe('string')
  })
  it('平文・非 JSON の 400 でもエラー本文を潰さない', async () => {
    proxy.mockResolvedValue({ status: 400, text: 'bad input' })
    const res = await call()
    expect(res.status).toBe(400)
    expect(await res.json()).toEqual({ error: 'bad input' })
  })
  it('管理者ヘッダーを転送する', async () => {
    proxy.mockResolvedValue({ status: 200, text: '{}' })
    await call()
    expect(proxy.mock.calls[0][2]?.headers).toMatchObject({ 'X-Admin-Email': 'a@example.com', 'X-Admin-Token': 't' })
  })
})

describe('タイムアウト', () => {
  it('取得・更新は15秒、generate は90秒', async () => {
    proxy.mockResolvedValue({ status: 200, text: '{}' })
    await questions.GET(req(), p)
    await generate(req('POST'), p)
    expect(proxy.mock.calls[0][2]?.timeoutMs).toBe(15_000)
    expect(proxy.mock.calls[1][2]?.timeoutMs).toBe(90_000)
  })
})

describe('リクエスト本文', () => {
  it('不正な JSON でも request.text() をそのまま Backend へ渡す（POST/PUT）', async () => {
    proxy.mockResolvedValue({ status: 400, text: 'invalid json' })
    await questions.POST(req('POST', '{broken'), p)
    await question.PUT(req('PUT', '{broken'), p)
    expect(proxy.mock.calls[0][2]?.body).toBe('{broken')
    expect(proxy.mock.calls[1][2]?.body).toBe('{broken')
  })
})

describe('204', () => {
  it('[qid] DELETE は本文なしの 204 を返す', async () => {
    proxy.mockResolvedValue({ status: 204, text: '' })
    const res = await question.DELETE(req('DELETE'), p)
    expect(res.status).toBe(204)
    expect(await res.text()).toBe('')
  })
})
