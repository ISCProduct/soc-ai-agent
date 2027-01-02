/**
 * @jest-environment node
 */
import { withBffToken } from '@/lib/bff-fetch'

const BACKEND = 'https://api.example.com'

function setup() {
  const base = jest.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response('ok'))
  const fetchWithToken = withBffToken(base as typeof fetch, BACKEND, 'bff-secret')
  const sentHeaders = () => new Headers(base.mock.calls[0][1]?.headers)
  return { base, fetchWithToken, sentHeaders }
}

describe('withBffToken', () => {
  test.each([
    ['文字列', `${BACKEND}/api/companies`],
    ['URL', new URL(`${BACKEND}/api/companies`)],
  ])('backend 宛て(%s)には内部トークンを付け、元のヘッダーと本文を残す', async (_name, input) => {
    const { base, fetchWithToken, sentHeaders } = setup()
    await fetchWithToken(input, { method: 'POST', body: '{}', headers: { 'X-User-ID': '1' } })
    expect(sentHeaders().get('X-Internal-Token')).toBe('bff-secret')
    expect(sentHeaders().get('X-User-ID')).toBe('1')
    expect(base.mock.calls[0][1]).toMatchObject({ method: 'POST', body: '{}' })
  })

  test('Request で渡しても、元のヘッダーを残して付ける', async () => {
    const { fetchWithToken, sentHeaders } = setup()
    await fetchWithToken(new Request(`${BACKEND}/api/x`, { headers: { 'X-User-ID': '1' } }))
    expect(sentHeaders().get('X-Internal-Token')).toBe('bff-secret')
    expect(sentHeaders().get('X-User-ID')).toBe('1')
  })

  test.each([
    ['別のホスト', 'https://api.github.com/user'],
    ['前方一致するだけの別ホスト', 'https://api.example.com.evil.test/x'],
    ['相対パス', '/api/companies'],
  ])('%s には付けない', async (_name, input) => {
    const { base, fetchWithToken } = setup()
    const init = { headers: { A: '1' } }
    await fetchWithToken(input, init)
    expect(base).toHaveBeenCalledWith(input, init)
  })

  test('トークン無しで来た X-Client-IP は捨てる（backend が詐称値を信用しないように）', async () => {
    const { fetchWithToken, sentHeaders } = setup()
    await fetchWithToken(`${BACKEND}/api/x`, { headers: { 'X-Client-IP': '198.51.100.1' } })
    expect(sentHeaders().has('X-Client-IP')).toBe(false)
  })

  test('clientIpHeaders が付けた組はそのまま通す', async () => {
    const { base, fetchWithToken } = setup()
    const init = { headers: { 'X-Client-IP': '203.0.113.5', 'X-Internal-Token': 'bff-secret' } }
    await fetchWithToken(`${BACKEND}/api/x`, init)
    expect(base).toHaveBeenCalledWith(`${BACKEND}/api/x`, init)
  })
})
