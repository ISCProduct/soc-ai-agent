/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/integrations/page-content'
import type { AdminSchoolAccess } from '@/lib/admin/school-access'

// 値はすべて合成値（SOCAIAGENT-857）
jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

let access: AdminSchoolAccess = { restricted: true, schools: [] }
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => access,
}))

const SCHOOL = { id: 5, organization_id: 1, name: '合成専門学校', status: 'active' }
const SCOPES = ['companies:read', 'exam_reports:write']
const CLIENT = {
  id: 1,
  school_id: 5,
  name: '合成ポータル',
  kind: 'oauth',
  client_id: 'ic_test',
  scopes: ['companies:read'],
  status: 'active',
  revoked_at: null,
  last_used_at: null,
  created_at: '2026-12-14T00:00:00Z',
}

function jsonResponse(status: number, body: unknown) {
  return { ok: status < 400, status, text: async () => JSON.stringify(body) } as Response
}

const originalFetch = global.fetch
let fetchMock: jest.Mock

beforeEach(() => {
  access = { restricted: true, schools: [SCHOOL] }
  fetchMock = jest.fn().mockResolvedValue(jsonResponse(200, { clients: [CLIENT], scopes: SCOPES }))
  global.fetch = fetchMock
})

afterEach(() => {
  global.fetch = originalFetch
})

test('一覧に名前・種類・権限・状態（文字）・最終利用を出す', async () => {
  render(<PageContent />)
  expect(await screen.findByText('合成ポータル')).toBeInTheDocument()
  expect(screen.getByText('● 有効')).toBeInTheDocument()
  expect(screen.getByText(/OAuth（推奨）/)).toBeInTheDocument()
  expect(screen.getByText('権限：会社の照会')).toBeInTheDocument()
  expect(screen.getByText(/最終利用：まだ使われていません/)).toBeInTheDocument()
})

test('読み込みに失敗したらエラーと再読み込みを出す', async () => {
  fetchMock.mockResolvedValueOnce(jsonResponse(500, { error: '' }))
  render(<PageContent />)
  expect(await screen.findByText('外部連携の認証情報を読み込めませんでした')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
  expect(await screen.findByText('合成ポータル')).toBeInTheDocument()
})

test('認証情報が無ければ発行を促す', async () => {
  fetchMock.mockResolvedValue(jsonResponse(200, { clients: [], scopes: SCOPES }))
  render(<PageContent />)
  expect(await screen.findByText('外部連携の認証情報はまだありません')).toBeInTheDocument()
})

test('担当校0件なら発行できないことを伝える', async () => {
  access = { restricted: true, schools: [] }
  fetchMock.mockResolvedValue(jsonResponse(200, { clients: [], scopes: SCOPES }))
  render(<PageContent />)
  expect(await screen.findByText('担当校が割り当てられていません')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '認証情報を発行する' })).toBeDisabled()
})

test('発行するを続けて押しても1件だけ発行する', async () => {
  render(<PageContent />)
  await screen.findByText('合成ポータル')
  fireEvent.click(screen.getAllByRole('button', { name: '認証情報を発行する' })[0])
  const dialog = await screen.findByRole('dialog')
  fetchMock.mockResolvedValueOnce(jsonResponse(201, {
    client: { ...CLIENT, id: 2, name: '新ポータル', client_id: 'ic_new' },
    client_secret: 'synthetic-secret-value',
  }))
  fireEvent.change(within(dialog).getByLabelText(/名前/), { target: { value: '新ポータル' } })
  fireEvent.click(within(dialog).getByLabelText('会社の照会（companies:read）'))
  const submit = within(dialog).getByRole('button', { name: '発行する' })
  // 描画が反映される前の2回目の押下（busy の state ではまだ止まらない）
  act(() => {
    submit.click()
    submit.click()
  })

  expect(await screen.findByDisplayValue('synthetic-secret-value')).toBeInTheDocument()
  expect(fetchMock).toHaveBeenCalledTimes(2)
})

test('発行すると秘密の値を一度だけ表示し、閉じたら再表示できない', async () => {
  render(<PageContent />)
  await screen.findByText('合成ポータル')
  fireEvent.click(screen.getAllByRole('button', { name: '認証情報を発行する' })[0])
  const dialog = await screen.findByRole('dialog')

  // 未入力では送らず、入力欄の近くで理由を出す
  fireEvent.click(within(dialog).getByRole('button', { name: '発行する' }))
  expect(within(dialog).getByText('名前を入力してください')).toBeInTheDocument()
  expect(within(dialog).getByText('権限を1つ以上選んでください')).toBeInTheDocument()
  expect(fetchMock).toHaveBeenCalledTimes(1)

  fetchMock.mockResolvedValueOnce(jsonResponse(201, {
    client: { ...CLIENT, id: 2, name: '新ポータル', client_id: 'ic_new' },
    client_secret: 'synthetic-secret-value',
  }))
  fireEvent.change(within(dialog).getByLabelText(/名前/), { target: { value: '新ポータル' } })
  fireEvent.click(within(dialog).getByLabelText('会社の照会（companies:read）'))
  fireEvent.click(within(dialog).getByRole('button', { name: '発行する' }))

  expect(await screen.findByDisplayValue('synthetic-secret-value')).toBeInTheDocument()
  expect(screen.getByText(/閉じると二度と表示できません/)).toBeInTheDocument()
  const [, init] = fetchMock.mock.calls[1]
  expect(JSON.parse(String(init.body))).toEqual({ school_id: 5, name: '新ポータル', kind: 'oauth', scopes: ['companies:read'] })

  fireEvent.click(screen.getByRole('button', { name: '控えたので閉じる' }))
  await waitFor(() => expect(screen.queryByDisplayValue('synthetic-secret-value')).not.toBeInTheDocument())
  // 一覧には新しい認証情報が加わるが、秘密の値は出ない
  expect(screen.getByText('新ポータル')).toBeInTheDocument()
  // 開き直しても前回の秘密の値は残らない
  fireEvent.click((await screen.findAllByRole('button', { name: '認証情報を発行する' }))[0])
  expect(await screen.findByRole('button', { name: '発行する' })).toBeInTheDocument()
  expect(screen.queryByDisplayValue('synthetic-secret-value')).not.toBeInTheDocument()
})

test('停止は確認してから行い、状態を文字で更新する', async () => {
  render(<PageContent />)
  fireEvent.click(await screen.findByRole('button', { name: '合成ポータル の認証情報を停止する' }))
  const dialog = await screen.findByRole('dialog')
  fetchMock.mockResolvedValueOnce(jsonResponse(200, { client: { ...CLIENT, status: 'revoked', revoked_at: '2026-12-14T01:00:00Z' } }))
  fireEvent.click(within(dialog).getByRole('button', { name: '停止する' }))
  expect(await screen.findByText('× 停止済み')).toBeInTheDocument()
  const [url, init] = fetchMock.mock.calls[1]
  expect(url).toBe('/api/admin/integrations/clients/1/revoke')
  expect(init.method).toBe('POST')
})
