/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

const originalFetch = global.fetch
const school = { id: 5, organization_id: 1, name: '第一学校', status: 'active' }

afterEach(() => {
  global.fetch = originalFetch
})

function respond(status: number, body: unknown) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status < 400, status, text: async () => JSON.stringify(body),
  })
}

test('担当校が1校なら選択を通知してから取得結果を渡し、選択欄は表示しない', async () => {
  const access = { restricted: true, schools: [school] }
  respond(200, access)
  const onChange = jest.fn()
  const onResolved = jest.fn()

  const { rerender } = render(<SchoolFilterSelect value={undefined} onChange={onChange} onResolved={onResolved} />)
  await waitFor(() => expect(onResolved).toHaveBeenCalledWith({ ok: true, access }))
  expect(onChange).toHaveBeenCalledWith(school.id)
  expect(onChange.mock.invocationCallOrder[0]).toBeLessThan(onResolved.mock.invocationCallOrder[0])
  expect(screen.queryByRole('combobox', { name: '学校' })).not.toBeInTheDocument()
  rerender(<SchoolFilterSelect value={school.id} onChange={() => {}} onResolved={() => {}} />)
  expect(global.fetch).toHaveBeenCalledTimes(1)
  expect(onResolved).toHaveBeenCalledTimes(1)
})

test('学校制限がなければ全学校を選べる', async () => {
  const access = { restricted: false, schools: [school] }
  respond(200, access)
  const onChange = jest.fn()
  const onResolved = jest.fn()

  render(<SchoolFilterSelect value={school.id} onChange={onChange} onResolved={onResolved} />)
  const select = await screen.findByRole('combobox', { name: '学校' })
  expect(onResolved).toHaveBeenCalledWith({ ok: true, access })
  fireEvent.mouseDown(select)
  fireEvent.click(await screen.findByRole('option', { name: '全学校' }))
  expect(onChange).toHaveBeenCalledTimes(1)
  expect(onChange).toHaveBeenCalledWith(undefined)
})

test.each([
  [403, { error: 'Forbidden' }, '学校アクセス情報を確認する権限がありません。担当の管理者に確認してください。'],
  [200, {}, '学校アクセス情報の取得に失敗しました'],
])('学校アクセスが確定できなければ失敗を一度通知する (%i)', async (status, body, error) => {
  respond(status, body)
  const onChange = jest.fn()
  const onResolved = jest.fn()

  render(<SchoolFilterSelect value={undefined} onChange={onChange} onResolved={onResolved} />)

  await waitFor(() => expect(onResolved).toHaveBeenCalledWith({ ok: false, error }))
  expect(onResolved).toHaveBeenCalledTimes(1)
  expect(onChange).not.toHaveBeenCalled()
  expect(screen.queryByRole('combobox', { name: '学校' })).not.toBeInTheDocument()
})
