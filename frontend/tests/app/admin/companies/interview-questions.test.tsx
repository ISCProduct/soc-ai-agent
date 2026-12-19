/**
 * @jest-environment jsdom
 */
import { act, render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/companies/[id]/interview-questions/page-content'

jest.mock('next/navigation', () => ({ useRouter: () => ({ replace: jest.fn() }), useParams: () => ({ id: '10' }) }))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

const QUESTION = {
  id: 1,
  company_id: 10,
  position: '',
  category: '志望動機',
  question_text: '志望理由を教えてください',
  priority: 0,
  is_required: true,
  evaluation_intent: '困難に直面したときの粘り強さ',
  created_at: '',
  updated_at: '',
}

function jsonRes(body: unknown, status = 200) {
  const raw = JSON.stringify(body)
  return { ok: status >= 200 && status < 300, status, text: async () => raw, json: async () => JSON.parse(raw) }
}

type Sent = { method: string; url: string; body: Record<string, unknown> }
const originalFetch = global.fetch
let sent: Sent[] = []

beforeEach(() => {
  sent = []
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    if (url === '/api/admin/me/school-access') return jsonRes({ restricted: false, schools: [] })
    if (method !== 'GET') {
      sent.push({ method, url, body: init?.body ? JSON.parse(String(init.body)) : {} })
      return jsonRes({ ...QUESTION })
    }
    if (url.includes('interview-questions')) return jsonRes({ questions: [QUESTION] })
    return jsonRes({ id: 10, name: 'テスト株式会社' })
  })
})

afterEach(() => {
  global.fetch = originalFetch
})

/** ダイアログの保存ボタン（キャンセルの次にある最後のボタン）を押す */
function clickSave() {
  const buttons = within(screen.getByRole('dialog')).getAllByRole('button')
  fireEvent.click(buttons[buttons.length - 1])
}

// #1092: 評価したい観点を、一覧で確認できる。
test('一覧に評価したい観点が表示される', async () => {
  render(<PageContent />)
  expect((await screen.findAllByText('観点: 困難に直面したときの粘り強さ')).length).toBeGreaterThan(0)
})

test('新しい質問を作るとき、評価したい観点を evaluation_intent として送る', async () => {
  render(<PageContent />)
  await screen.findAllByText('志望理由を教えてください')
  fireEvent.click(screen.getByRole('button', { name: /質問を追加/ }))
  fireEvent.change(screen.getByLabelText(/質問文/), { target: { value: '最近学んだことを教えてください' } })
  fireEvent.change(screen.getByLabelText('評価したい観点（意図）'), { target: { value: '学び続ける姿勢' } })
  clickSave()
  await waitFor(() => expect(sent).toHaveLength(1))
  expect(sent[0].method).toBe('POST')
  expect(sent[0].body.evaluation_intent).toBe('学び続ける姿勢')
})

test('編集では今の観点がフォームに入り、空にして保存すると空文字を送って消す', async () => {
  render(<PageContent />)
  fireEvent.click((await screen.findAllByRole('button', { name: '質問を編集' }))[0])
  const intent = screen.getByLabelText('評価したい観点（意図）') as HTMLTextAreaElement
  expect(intent.value).toBe('困難に直面したときの粘り強さ')
  fireEvent.change(intent, { target: { value: '' } })
  clickSave()
  await waitFor(() => expect(sent).toHaveLength(1))
  expect(sent[0].method).toBe('PUT')
  expect(sent[0].body.evaluation_intent).toBe('')
})

// SOCAIAGENT-692: 面接質問の書き込みはシステム管理者のみ。担当校付きの教員・職員には操作を出さない。
test('システム管理者でなければ追加・生成・編集・削除の操作を出さない', async () => {
  const baseFetch = global.fetch as jest.Mock
  const base = baseFetch.getMockImplementation()!
  baseFetch.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input).includes('school-access')) return jsonRes({ restricted: true, schools: [] })
    return base(input, init)
  })
  render(<PageContent />)
  await screen.findAllByText('志望理由を教えてください')
  await screen.findByText(/システム管理者のみ/)
  expect(screen.queryByRole('button', { name: /質問を追加/ })).toBeNull()
  expect(screen.queryByRole('button', { name: /AIで自動生成/ })).toBeNull()
  expect(screen.queryByRole('button', { name: '質問を編集' })).toBeNull()
  expect(screen.queryByRole('button', { name: '質問を削除' })).toBeNull()
})

test('システム管理者には追加・生成・編集・削除の操作を出す', async () => {
  render(<PageContent />)
  await screen.findAllByText('志望理由を教えてください')
  expect(await screen.findByRole('button', { name: /質問を追加/ })).toBeTruthy()
  expect(screen.getByRole('button', { name: /AIで自動生成/ })).toBeTruthy()
  expect(screen.getAllByRole('button', { name: '質問を編集' }).length).toBeGreaterThan(0)
})

test('削除の失敗理由を確認ダイアログに表示し、続けて削除を試せる', async () => {
  const fetchMock = jest.mocked(global.fetch)
  const respond = fetchMock.getMockImplementation()!
  const deletes = jest.fn()
    .mockResolvedValueOnce(jsonRes({ message: 'この質問の削除は許可されていません' }, 403))
    .mockResolvedValueOnce({ ok: true, status: 204, text: async () => '' })
  fetchMock.mockImplementation((input, init) => init?.method === 'DELETE' ? deletes(input) : respond(input, init))

  render(<PageContent />)
  fireEvent.click((await screen.findAllByRole('button', { name: '質問を削除' }))[0])
  const dialog = within(screen.getByRole('dialog'))
  fireEvent.click(dialog.getByRole('button', { name: '削除' }))

  expect(await dialog.findByRole('alert')).toHaveTextContent('この質問の削除は許可されていません')
  expect(screen.queryByText('質問を削除しました')).not.toBeInTheDocument()
  fireEvent.click(dialog.getByRole('button', { name: '削除' }))

  expect(await screen.findByText('質問を削除しました')).toBeInTheDocument()
  expect(deletes).toHaveBeenCalledTimes(2)
  expect(deletes).toHaveBeenCalledWith('/api/admin/companies/10/interview-questions/1')
})

test('削除処理中は重複送信とダイアログの閉鎖を防ぎ、失敗後は権限案内を出す', async () => {
  const fetchMock = jest.mocked(global.fetch)
  const respond = fetchMock.getMockImplementation()!
  let finishDelete!: (response: ReturnType<typeof jsonRes>) => void
  const deleting = new Promise<ReturnType<typeof jsonRes>>((resolve) => { finishDelete = resolve })
  const deleteRequest = jest.fn(() => deleting)
  fetchMock.mockImplementation((input, init) =>
    init?.method === 'DELETE' ? deleteRequest() as Promise<Response> : respond(input, init))

  render(<PageContent />)
  fireEvent.click((await screen.findAllByRole('button', { name: '質問を削除' }))[0])
  const dialog = screen.getByRole('dialog')
  const confirm = within(dialog).getByRole('button', { name: '削除' })
  const cancel = within(dialog).getByRole('button', { name: 'キャンセル' })
  fireEvent.click(confirm)
  expect(confirm).toBeDisabled()
  expect(cancel).toBeDisabled()
  fireEvent.click(confirm)
  fireEvent.click(cancel)
  fireEvent.keyDown(dialog, { key: 'Escape' })
  const backdrop = dialog.closest('.MuiDialog-root')?.querySelector('.MuiDialog-container')
  expect(backdrop).toBeInTheDocument()
  fireEvent.mouseDown(backdrop!)
  fireEvent.click(backdrop!)
  expect(dialog).toBeInTheDocument()
  expect(deleteRequest).toHaveBeenCalledTimes(1)

  await act(async () => finishDelete(jsonRes({ error: 'Forbidden' }, 403)))
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('この質問を削除する権限がありません。担当の管理者に確認してください。')
  expect(confirm).toBeEnabled()
  expect(cancel).toBeEnabled()
})
