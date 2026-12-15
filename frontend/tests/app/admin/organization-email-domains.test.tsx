/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { OrganizationEmailDomainsSection } from '@/components/admin/OrganizationEmailDomainsSection'

// SOCAIAGENT-987: 学園の編集画面の「メールのドメイン」欄（システム管理者のみ）

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({ 'X-Admin-Email': 'a@example.com' }) },
}))

type Reply = { ok: boolean; status: number; json: () => Promise<unknown> }
const reply = (status: number, body: unknown): Promise<Reply> =>
  Promise.resolve({ ok: status < 400, status, json: async () => body })

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

describe('OrganizationEmailDomainsSection', () => {
  it('改行・カンマ区切りのドメインを小文字・重複なしの配列で保存し、保存後の値を出す', async () => {
    const fetchMock = jest.fn(() => reply(200, { id: 7, email_domains: ['a.example.ac.jp', 'gn.a.example.ac.jp'] }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<OrganizationEmailDomainsSection organizationId="7" initial={[]} />)

    fireEvent.change(screen.getByLabelText(/メールのドメイン/), {
      target: { value: 'A.example.ac.jp\ngn.a.example.ac.jp, a.example.ac.jp ' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'メールのドメインを保存' }))

    expect(await screen.findByText('保存しました')).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/admin/organizations/7')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ email_domains: ['a.example.ac.jp', 'gn.a.example.ac.jp'] })
    expect(screen.getByLabelText(/メールのドメイン/)).toHaveValue('a.example.ac.jp\ngn.a.example.ac.jp')
  })

  it('409 は理由を出し、成功扱いにしない', async () => {
    global.fetch = jest.fn(() =>
      reply(409, { error: 'このドメインは別の学園で使われています: a.example.ac.jp' })
    ) as unknown as typeof fetch
    render(<OrganizationEmailDomainsSection organizationId="7" initial={['a.example.ac.jp']} />)
    fireEvent.click(screen.getByRole('button', { name: 'メールのドメインを保存' }))
    expect(await screen.findByText(/別の学園で使われています: a.example.ac.jp/)).toBeInTheDocument()
    expect(screen.queryByText('保存しました')).not.toBeInTheDocument()
  })

  it('通信の失敗も理由を出す', async () => {
    global.fetch = jest.fn(() => Promise.reject(new Error('network'))) as unknown as typeof fetch
    render(<OrganizationEmailDomainsSection organizationId="7" initial={[]} />)
    fireEvent.click(screen.getByRole('button', { name: 'メールのドメインを保存' }))
    expect(await screen.findByText(/保存できませんでした/)).toBeInTheDocument()
  })
})
