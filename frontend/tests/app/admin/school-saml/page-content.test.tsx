/**
 * @jest-environment jsdom
 */
import { render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/school-saml/page-content'
import type { AdminSchoolAccess } from '@/lib/admin/school-access'

const replace = jest.fn()
jest.mock('next/navigation', () => ({ useRouter: () => ({ replace }) }))

let storedUser: { is_admin?: boolean; is_staff?: boolean } = { is_admin: true }
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => storedUser,
    getAdminFetchHeaders: () => ({}),
  },
}))

let access: AdminSchoolAccess = { restricted: true, schools: [] }
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => access,
}))

const SCHOOL = { id: 7, organization_id: 3, name: '情報科学専門学校', status: 'active' }
const CONFIG = {
  status: 'disabled',
  idp_metadata_xml: '',
  idp_display_name: '',
  attr_email: '',
  attr_name: '',
  attr_affiliation: '',
  student_values: 'student',
  allowed_email_domains: 'st.example.ac.jp',
  sp: { entity_id: 'https://sp.test/7', acs_url: 'https://sp.test/7/acs', metadata_url: 'https://sp.test/7/metadata' },
}

const originalFetch = global.fetch

beforeEach(() => {
  replace.mockClear()
  global.fetch = jest.fn().mockResolvedValue({ ok: true, json: async () => CONFIG })
})

afterEach(() => {
  global.fetch = originalFetch
})

test('職員は設定できないので管理メニューへ戻す', async () => {
  storedUser = { is_admin: false, is_staff: true }
  access = { restricted: true, schools: [SCHOOL] }
  render(<PageContent />)
  await waitFor(() => expect(replace).toHaveBeenCalledWith('/admin'))
  expect(global.fetch).not.toHaveBeenCalled()
})

test('学校の管理者は担当校を設定できるが、許すドメインは変えられない', async () => {
  storedUser = { is_admin: true }
  access = { restricted: true, schools: [SCHOOL] }
  render(<PageContent />)
  const domains = await screen.findByLabelText('ログインを許すメールのドメイン（カンマ区切り）')
  expect(domains).toBeDisabled()
  expect(domains).toHaveValue('st.example.ac.jp')
  expect(screen.getByText(/ドメインはシステム管理者だけが変更できます/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'この設定で保存する' })).toBeEnabled()
  expect(replace).not.toHaveBeenCalled()
})

test('システム管理者は許すドメインを変えられる', async () => {
  storedUser = { is_admin: true }
  access = { restricted: false, schools: [SCHOOL] }
  render(<PageContent />)
  const domains = await screen.findByLabelText('ログインを許すメールのドメイン（カンマ区切り）')
  expect(domains).toBeEnabled()
})

test('担当校が無い学校の管理者には、割り当てを依頼するよう案内する', async () => {
  storedUser = { is_admin: true }
  access = { restricted: true, schools: [] }
  render(<PageContent />)
  expect(await screen.findByText(/担当している学校がありません/)).toBeInTheDocument()
})
