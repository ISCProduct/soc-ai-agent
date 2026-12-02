import { jsonFromProxyResult } from '@/lib/admin/backend-proxy'

// SOCAIAGENT-812: Backend の応答を画面向けの JSON に直す。空白だけの本文も空として扱う
describe('jsonFromProxyResult', () => {
  it.each([
    ['JSON の 200', { status: 200, text: '{"total":3}' }, { total: 3 }],
    ['JSON の 500', { status: 500, text: '{"error":"集計に失敗しました"}' }, { error: '集計に失敗しました' }],
    ['JSON でない 200', { status: 200, text: 'ok' }, { message: 'ok' }],
    ['JSON でない 502', { status: 502, text: '<html>Bad Gateway</html>' }, { error: '<html>Bad Gateway</html>' }],
    ['空の 200', { status: 200, text: '' }, {}],
    ['空の 502', { status: 502, text: '' }, { error: 'バックエンドから空の応答が返りました' }],
    ['空白だけの 200', { status: 200, text: '  \n' }, {}],
    ['空白だけの 502', { status: 502, text: '  ' }, { error: 'バックエンドから空の応答が返りました' }],
  ])('%s は、状態をそのままに、決まった形の JSON にする', async (_label, result, body) => {
    const res = jsonFromProxyResult(result)
    expect(res.status).toBe(result.status)
    await expect(res.json()).resolves.toEqual(body)
  })
})
