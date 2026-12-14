/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { OrganizationLoginSettingsSection } from '@/components/admin/OrganizationLoginSettingsSection'

// SOCAIAGENT-985: 学園の編集画面の「学校のアカウントでのログイン」欄（システム管理者のみ）

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({ 'X-Admin-Email': 'a@example.com' }) },
}))

const TENANT = 'a4c016dc-3344-4772-a9f5-36f70ba1bfc0'
const CONSENT = `https://login.microsoftonline.com/${TENANT}/adminconsent?client_id=x&redirect_uri=y`

type Reply = { ok: boolean; status: number; json: () => Promise<unknown> }
const reply = (status: number, body: unknown): Promise<Reply> =>
  Promise.resolve({ ok: status < 400, status, json: async () => body })

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

describe('OrganizationLoginSettingsSection', () => {
  it('ドメイン（複数）・方式・テナント ID を保存し、同意の URL を出す', async () => {
    const fetchMock = jest.fn(() =>
      reply(200, { id: 7, login_method: 'microsoft', email_domains: ['a.example.ac.jp', 'gn.a.example.ac.jp'], entra_tenant_id: TENANT, microsoft_admin_consent_url: CONSENT })
    )
    global.fetch = fetchMock as unknown as typeof fetch
    render(<OrganizationLoginSettingsSection organizationId="7" initial={{ login_method: 'none', email_domains: [], entra_tenant_id: null }} />)

    fireEvent.mouseDown(screen.getByRole('combobox', { name: 'ログイン方式' }))
    fireEvent.click(await screen.findByRole('option', { name: /Microsoft/ }))
    fireEvent.change(screen.getByLabelText(/メールのドメイン/), { target: { value: 'A.example.ac.jp\ngn.a.example.ac.jp, ' } })
    fireEvent.change(screen.getByLabelText(/Entra のテナント ID/), { target: { value: ` ${TENANT} ` } })
    fireEvent.click(screen.getByRole('button', { name: 'ログインの設定を保存' }))

    expect(await screen.findByText('保存しました')).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/admin/organizations/7')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({
      login_method: 'microsoft',
      email_domains: ['a.example.ac.jp', 'gn.a.example.ac.jp'],
      entra_tenant_id: TENANT,
    })
    expect(screen.getByDisplayValue(CONSENT)).toBeInTheDocument()
  })

  it('409 は理由を項目の近くに出し、成功扱いにしない', async () => {
    global.fetch = jest.fn(() =>
      reply(409, { error: 'このドメインは別の学園（または学校の SAML）で使われています: a.example.ac.jp' })
    ) as unknown as typeof fetch
    render(<OrganizationLoginSettingsSection organizationId="7" initial={{ login_method: 'saml', email_domains: ['a.example.ac.jp'], entra_tenant_id: null }} />)
    fireEvent.click(screen.getByRole('button', { name: 'ログインの設定を保存' }))
    expect(await screen.findByText(/別の学園（または学校の SAML）で使われています/)).toBeInTheDocument()
    expect(screen.queryByText('保存しました')).not.toBeInTheDocument()
  })

  it('同意の URL をコピーできる', async () => {
    const writeText = jest.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    render(
      <OrganizationLoginSettingsSection
        organizationId="7"
        initial={{ login_method: 'microsoft', email_domains: ['a.example.ac.jp'], entra_tenant_id: TENANT, microsoft_admin_consent_url: CONSENT }}
      />
    )
    fireEvent.click(screen.getByRole('button', { name: '同意の URL をコピー' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(CONSENT))
    expect(await screen.findByText('コピーしました')).toBeInTheDocument()
  })

  it('方式が Microsoft 以外なら同意の URL を出さない', () => {
    render(<OrganizationLoginSettingsSection organizationId="7" initial={{ login_method: 'none', email_domains: [], entra_tenant_id: null }} />)
    expect(screen.queryByRole('button', { name: '同意の URL をコピー' })).not.toBeInTheDocument()
  })
})
