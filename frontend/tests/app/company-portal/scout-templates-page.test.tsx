/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import ScoutTemplatesPage from '@/app/company-portal/scout-templates/page'
import { companyScoutService, type ScoutTemplate } from '@/lib/company/scouts'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
  },
}))

jest.mock('@/lib/company/scouts', () => ({
  companyScoutService: {
    listTemplates: jest.fn(),
    createTemplate: jest.fn(),
    updateTemplate: jest.fn(),
    deleteTemplate: jest.fn(),
  },
}))

const scouts = companyScoutService as jest.Mocked<typeof companyScoutService>
const stamp = '2026-01-01T00:00:00Z'

function template(id: number, title: string, body: string): ScoutTemplate {
  return { id, title, body, created_at: stamp, updated_at: stamp }
}

function deferred<T>() {
  let resolve: (value: T) => void = () => {}
  let reject: (reason: unknown) => void = () => {}
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('スカウトテンプレート', () => {
  beforeEach(() => {
    scouts.listTemplates.mockReset()
    scouts.createTemplate.mockReset()
    scouts.updateTemplate.mockReset()
    scouts.deleteTemplate.mockReset()
    scouts.listTemplates.mockResolvedValue({ items: [template(3, '既存', '本文')] })
    scouts.createTemplate.mockResolvedValue(template(4, '新規', '本文です'))
    scouts.updateTemplate.mockResolvedValue(template(3, '既存', '本文'))
    scouts.deleteTemplate.mockResolvedValue(undefined)
  })

  async function fillAndSave(title = '案内', body = '本文です') {
    fireEvent.change(await screen.findByLabelText(/タイトル/), { target: { value: title } })
    fireEvent.change(screen.getByLabelText(/本文/), { target: { value: body } })
    fireEvent.click(screen.getByRole('button', { name: 'テンプレートを保存' }))
  }

  it('保存を続けて押しても作成は1回で、保存中は押せない', async () => {
    const pending = deferred<ScoutTemplate>()
    scouts.createTemplate.mockReturnValue(pending.promise)
    render(<ScoutTemplatesPage />)
    await fillAndSave()
    const button = screen.getByRole('button', { name: '保存中…' })
    expect(button).toBeDisabled()
    fireEvent.click(button)
    expect(scouts.createTemplate).toHaveBeenCalledTimes(1)
    await act(async () => pending.resolve(template(4, '案内', '本文です')))
    expect(await screen.findByRole('button', { name: 'テンプレートを保存' })).toBeEnabled()
  })

  it('空白だけでは送らず、足りない欄を知らせる', async () => {
    render(<ScoutTemplatesPage />)
    fireEvent.change(await screen.findByLabelText(/タイトル/), { target: { value: '   ' } })
    fireEvent.change(screen.getByLabelText(/本文/), { target: { value: '本文です' } })
    fireEvent.click(screen.getByRole('button', { name: 'テンプレートを保存' }))
    expect(await screen.findByText('タイトルは必須です')).toBeInTheDocument()
    expect(scouts.createTemplate).not.toHaveBeenCalled()

    fireEvent.change(screen.getByLabelText(/タイトル/), { target: { value: '案内' } })
    fireEvent.change(screen.getByLabelText(/本文/), { target: { value: '  ' } })
    fireEvent.click(screen.getByRole('button', { name: 'テンプレートを保存' }))
    expect(await screen.findByText('本文は必須です')).toBeInTheDocument()
    expect(scouts.createTemplate).not.toHaveBeenCalled()
  })

  it('編集中の更新も続けて押しても1回だけ', async () => {
    const pending = deferred<ScoutTemplate>()
    scouts.updateTemplate.mockReturnValue(pending.promise)
    render(<ScoutTemplatesPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'この文面を編集' }))
    fireEvent.click(screen.getByRole('button', { name: 'テンプレートを更新' }))
    fireEvent.click(screen.getByRole('button', { name: '保存中…' }))
    expect(scouts.updateTemplate).toHaveBeenCalledTimes(1)
    await act(async () => pending.resolve(template(3, '既存', '本文')))
  })

  it('保存に失敗しても入力は残り、もう一度保存できる', async () => {
    scouts.createTemplate.mockRejectedValueOnce(new Error('保存できませんでした'))
    render(<ScoutTemplatesPage />)
    fireEvent.change(await screen.findByLabelText(/タイトル/), { target: { value: '案内' } })
    fireEvent.change(screen.getByLabelText(/本文/), { target: { value: '本文です' } })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'テンプレートを保存' }))
    })
    expect(await screen.findByText('保存できませんでした')).toBeInTheDocument()
    expect(screen.getByLabelText(/タイトル/)).toHaveValue('案内')
    scouts.createTemplate.mockResolvedValue(template(4, '案内', '本文です'))
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'テンプレートを保存' }))
    })
    expect(scouts.createTemplate).toHaveBeenCalledTimes(2)
  })

  it('キャンセルで閉じる間も対象名を表示し、別の対象を開くと確認文が切り替わる', async () => {
    scouts.listTemplates.mockResolvedValue({
      items: [template(3, '既存', '本文'), template(4, '別のテンプレート', '別の本文')],
    })
    render(<ScoutTemplatesPage />)
    fireEvent.click((await screen.findAllByRole('button', { name: '削除' }))[0])
    const dialog = screen.getByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    expect(dialog).toHaveTextContent('「既存」を削除します')
    expect(scouts.deleteTemplate).not.toHaveBeenCalled()
    await waitFor(() => expect(dialog).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: '削除' })[1])
    const nextDialog = screen.getByRole('dialog')
    expect(nextDialog).toHaveAccessibleDescription(expect.stringContaining('「別のテンプレート」を削除します'))
    scouts.listTemplates.mockResolvedValueOnce({ items: [template(3, '既存', '本文')] })
    await act(async () => {
      fireEvent.click(within(nextDialog).getByRole('button', { name: '削除する' }))
    })
    expect(scouts.deleteTemplate).toHaveBeenCalledTimes(1)
    expect(scouts.deleteTemplate).toHaveBeenCalledWith(4)
    await waitFor(() => expect(nextDialog).not.toBeInTheDocument())
  })

  it('初回の一覧取得に失敗したときは削除完了の案内を表示しない', async () => {
    scouts.listTemplates.mockRejectedValueOnce(new Error('一覧を取得できませんでした'))
    render(<ScoutTemplatesPage />)
    expect(await screen.findByRole('alert')).toHaveTextContent('一覧を取得できませんでした')
    expect(screen.getByRole('alert')).not.toHaveTextContent('削除は完了しています')
  })

  it('削除を続けて押しても1回で、失敗したら知らせてもう一度押せる', async () => {
    const pending = deferred<void>()
    scouts.listTemplates.mockResolvedValueOnce({
      items: [template(3, '既存', '本文'), template(4, '別のテンプレート', '別の本文')],
    })
    scouts.deleteTemplate.mockReturnValueOnce(pending.promise)
    render(<ScoutTemplatesPage />)
    fireEvent.click((await screen.findAllByRole('button', { name: '削除' }))[0])
    const dialog = screen.getByRole('dialog')
    const remove = within(dialog).getByRole('button', { name: '削除する' })
    const cancel = within(dialog).getByRole('button', { name: 'キャンセル' })
    fireEvent.click(remove)
    fireEvent.click(remove)
    expect(remove).toBeDisabled()
    expect(cancel).toBeDisabled()
    expect(scouts.deleteTemplate).toHaveBeenCalledTimes(1)
    expect(scouts.deleteTemplate).toHaveBeenCalledWith(3)

    await act(async () => pending.reject(new Error('削除に失敗しました')))
    expect(within(dialog).getByRole('alert')).toHaveTextContent('削除に失敗しました')
    expect(remove).toBeEnabled()

    const refresh = deferred<{ items: ScoutTemplate[] }>()
    scouts.listTemplates.mockReturnValueOnce(refresh.promise)
    await act(async () => { fireEvent.click(remove) })
    expect(scouts.deleteTemplate).toHaveBeenCalledTimes(2)
    expect(dialog).toHaveTextContent('「既存」を削除します')
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    expect(screen.queryByText('既存')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '削除' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'テンプレートを保存' })).toBeDisabled()
    await act(async () => refresh.reject(new Error('一覧を取得できませんでした')))
    // 一覧の取得の失敗として出し、ページ全体ではなくこの一覧を取り直せるようにする（SOCAIAGENT-1015）
    expect(screen.getByRole('alert')).toHaveTextContent('一覧を取得できませんでした 削除は完了しています。')
    expect(within(screen.getByRole('alert')).getByRole('button', { name: '再読み込み' })).toBeEnabled()
    // 取得できなかった古い一覧（と削除ボタン）は出さない。操作は押せないまま固まらない
    expect(screen.queryByRole('button', { name: '削除' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'テンプレートを保存' })).toBeEnabled()
  })
})

// SOCAIAGENT-1015: 一覧の取得の失敗を「テンプレートが 0 件」と誤解させない
describe('スカウトテンプレートの一覧の取得失敗', () => {
  beforeEach(() => {
    scouts.listTemplates.mockReset()
  })

  it('一覧の取得に失敗したら、エラーと再読み込みだけを出し「まだテンプレートがありません」は出さない', async () => {
    scouts.listTemplates.mockRejectedValueOnce(new Error('リクエストに失敗しました'))
    render(<ScoutTemplatesPage />)

    expect(await screen.findByText('テンプレートを取得できませんでした')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
    expect(screen.queryByText('まだテンプレートがありません')).not.toBeInTheDocument()
  })

  it('再読み込みで取得できたら、エラーを消して一覧を出す', async () => {
    scouts.listTemplates
      .mockRejectedValueOnce(new Error('リクエストに失敗しました'))
      .mockResolvedValueOnce({ items: [template(3, '既存', '本文')] })
    render(<ScoutTemplatesPage />)

    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('既存')).toBeInTheDocument()
    expect(screen.queryByText('テンプレートを取得できませんでした')).not.toBeInTheDocument()
  })

  it('取得できて 0 件のときは「まだテンプレートがありません」を出す', async () => {
    scouts.listTemplates.mockResolvedValueOnce({ items: [] })
    render(<ScoutTemplatesPage />)

    expect(await screen.findByText('まだテンプレートがありません')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '再読み込み' })).not.toBeInTheDocument()
  })
})
