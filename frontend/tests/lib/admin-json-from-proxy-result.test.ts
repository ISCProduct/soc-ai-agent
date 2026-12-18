import { jsonFromProxyResult, proxyErrorResponse } from '@/lib/admin/backend-proxy'
import { GATEWAY_USER_MESSAGE } from '@/lib/user-facing-error'

// SOCAIAGENT-812: Backend の応答を画面向けの JSON に直す。空白だけの本文も空として扱う
describe('jsonFromProxyResult', () => {
  it.each([
    ['JSON の 200', { status: 200, text: '{"total":3}' }, { total: 3 }],
    ['JSON の 500', { status: 500, text: '{"error":"集計に失敗しました"}' }, { error: '集計に失敗しました' }],
    ['JSON でない 200', { status: 200, text: 'ok' }, { message: 'ok' }],
    ['JSON でない 502', { status: 502, text: '<html>Bad Gateway</html>' }, { error: '<html>Bad Gateway</html>' }],
    ['空の 200', { status: 200, text: '' }, {}],
    ['空の 403', { status: 403, text: '' }, {}],
    ['空の 502', { status: 502, text: '' }, { error: 'バックエンドから空の応答が返りました' }],
    ['空白だけの 200', { status: 200, text: '  \n' }, {}],
    ['空白だけの 502', { status: 502, text: '  ' }, { error: 'バックエンドから空の応答が返りました' }],
  ])('%s は、状態をそのままに、決まった形の JSON にする', async (_label, result, body) => {
    const res = jsonFromProxyResult(result)
    expect(res.status).toBe(result.status)
    await expect(res.json()).resolves.toEqual(body)
  })
})

describe('proxyErrorResponse', () => {
  it.each([
    ['getaddrinfo ENOTFOUND internal.example:8080', 503, GATEWAY_USER_MESSAGE],
    ['connect ECONNREFUSED 127.0.0.1:9', 503, GATEWAY_USER_MESSAGE],
    ['Request timeout internal.example:8080', 504, '処理がタイムアウトしました。時間をおいて再度お試しください。'],
  ])('接続例外を固定文言とHTTPステータスに変換する (%s)', async (message, status, expected) => {
    const response = proxyErrorResponse(new Error(message))
    expect(response.status).toBe(status)
    await expect(response.json()).resolves.toEqual({ error: expected })
  })
})
