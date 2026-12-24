/**
 * @jest-environment jsdom
 */
import { StrictMode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StudentDetailContent } from '@/components/company-portal/StudentDetailContent'
import type { StudentTag } from '@/lib/company/students'
import { companyScoutService } from '@/lib/company/scouts'
import { companyProfileService } from '@/lib/company/profile'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1, name: '担当者' }),
    ensureFreshToken: jest.fn().mockResolvedValue(undefined),
    getAuthHeaders: () => ({}),
  },
}))

jest.mock('@/lib/company/scouts', () => {
  const actual = jest.requireActual<typeof import('@/lib/company/scouts')>('@/lib/company/scouts')
  return {
    ...actual,
    companyScoutService: {
      listTemplates: jest.fn().mockResolvedValue({
        items: [
          {
            id: 1,
            title: '案内',
            body: '{{学生名}}さん、{{企業名}}です',
            created_at: '',
            updated_at: '',
          },
        ],
      }),
      cooldown: jest.fn().mockResolvedValue({ user_id: 5, remaining_ms: 0, blocked: false }),
      send: jest.fn(),
    },
  }
})

jest.mock('@/lib/company/profile', () => ({
  companyProfileService: {
    get: jest.fn().mockResolvedValue({ name: 'デモ株式会社' }),
  },
}))

const originalFetch = globalThis.fetch
const fetchMock = jest.fn()
const getProfile = companyProfileService.get as jest.Mock
const existingTag = { id: 3, tag_name: '面接予定' }

function jsonResponse(status: number, body?: unknown) {
  return { ok: status < 400, status, json: async () => body }
}

function visibleStudent(name: string, tags: StudentTag[] = []) {
  fetchMock.mockResolvedValueOnce(jsonResponse(200, {
    analysis: {
      user_id: 5,
      name,
      interview_reports: [],
    },
    tags,
  }))
}

describe('StudentDetailContent', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    globalThis.fetch = fetchMock
  })

  afterEach(() => {
    globalThis.fetch = originalFetch
  })

  // SOCAIAGENT-1011: AI の要約を確定した評価として受け取らせない
  it('AI分析サマリーの見出しの直下に、AIが整理した参考情報である旨を出す', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      analysis: {
        user_id: 5,
        name: '山田太郎',
        chat_summary: { strengths: '粘り強い', weaknesses: '発言が短い', recommended_working_style: 'チーム' },
        interview_reports: [],
      },
      tags: [],
    }))
    render(<StudentDetailContent userId={5} />)

    const heading = await screen.findByText('AI分析サマリー')
    const note = screen.getByText('AIが面接・診断の記録から整理した参考情報です。適性を断定するものではありません。')
    expect(heading.nextElementSibling).toBe(note)
    expect(screen.getByText('発言が短い')).toBeInTheDocument()
  })

  it('AI分析サマリーが無い学生には、注記も出さない', async () => {
    visibleStudent('山田太郎')
    render(<StudentDetailContent userId={5} />)

    expect(await screen.findByRole('heading', { level: 1, name: '山田太郎' })).toBeInTheDocument()
    expect(screen.queryByText(/整理した参考情報です/)).not.toBeInTheDocument()
  })

  it('公開済み学生の氏名を見出しとスカウト文面に使う', async () => {
    visibleStudent('山田太郎')
    render(<StudentDetailContent userId={5} />)

    expect(await screen.findByRole('heading', { level: 1, name: '山田太郎' })).toBeInTheDocument()
    expect(screen.queryByText(/学生 #/)).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'スカウトする' }))

    expect(await screen.findByText('山田太郎さん向けに、定型文を差し込んで送ります。')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText('山田太郎さん、デモ株式会社です')).toBeInTheDocument()
    })
    expect(companyScoutService.listTemplates).toHaveBeenCalled()
  })

  it('氏名が空のときはIDの仮名にしない', async () => {
    visibleStudent('  ')
    render(<StudentDetailContent userId={5} />)

    expect(await screen.findByRole('heading', { name: '氏名非公開' })).toBeInTheDocument()
    expect(screen.queryByText(/学生 #5/)).not.toBeInTheDocument()
  })

  it('企業名の取得に失敗したらスカウトを送れない', async () => {
    getProfile.mockRejectedValueOnce(new Error('取得に失敗しました'))
    visibleStudent('山田太郎')
    render(<StudentDetailContent userId={5} />)

    fireEvent.click(await screen.findByRole('button', { name: 'スカウトする' }))

    expect(await screen.findByText('取得に失敗しました')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'スカウトを送る' })).toBeDisabled()
    expect(screen.queryByText(/貴社/)).not.toBeInTheDocument()
    expect(companyScoutService.send).not.toHaveBeenCalled()
  })

  it('追加を連続送信しても1回だけ要求し、成功後にタグ一覧を更新する', async () => {
    visibleStudent('山田太郎', [existingTag])
    const pending = Promise.withResolvers<ReturnType<typeof jsonResponse>>()
    fetchMock.mockReturnValue(pending.promise)
    render(<StudentDetailContent userId={5} />)

    const input = await screen.findByRole('textbox', { name: 'タグを追加' })
    const add = screen.getByRole('button', { name: '追加' })
    const form = (add as HTMLButtonElement).form!
    fireEvent.change(input, { target: { value: '  ' } })
    expect(add).toBeDisabled()
    fireEvent.submit(form)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    fireEvent.change(input, { target: { value: '  即戦力  ' } })

    // 再描画前に続けてフォーム送信が届く場合も、POST は1回だけ。
    act(() => {
      fireEvent.click(add)
      fireEvent.submit(form)
    })
    const existingChip = screen.getByRole('button', { name: '面接予定' })
    fireEvent.keyUp(existingChip, { key: 'Delete' })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock).toHaveBeenLastCalledWith('/api/company-portal/students/5/tags', expect.objectContaining({
      method: 'POST',
      body: JSON.stringify({ tag_name: '即戦力' }),
    }))
    expect(input).toBeDisabled()
    expect(screen.getByRole('button', { name: '追加中…' })).toBeDisabled()
    expect(existingChip).toHaveAttribute('aria-disabled', 'true')

    pending.resolve(jsonResponse(201, { tags: [existingTag, { id: 4, tag_name: '即戦力' }] }))
    expect(await screen.findByText('即戦力')).toBeInTheDocument()
    expect(input).toBeEnabled()
    expect(input).toHaveValue('')
    expect(add).toBeDisabled()
  })

  it.each([
    ['ログインの有効期限切れ', jsonResponse(401, { error: 'Unauthorized' }), 'ログインの有効期限が切れました。再度ログインしてください。'],
    ['message の理由', jsonResponse(403, { message: '審査が完了するまでタグを追加できません' }), '審査が完了するまでタグを追加できません'],
    ['error の理由', jsonResponse(400, { message: ' ', error: '入力内容が不正です' }), '入力内容が不正です'],
    ['理由がない応答', jsonResponse(500, {}), 'タグの追加に失敗しました'],
    ['サーバー内部のエラー', jsonResponse(500, { error: 'failed to resolve company user' }), 'タグの追加に失敗しました'],
    ['接続先の障害', jsonResponse(503, { error: 'upstream_error' }), 'ただいま接続できません。しばらくしてから再試行してください。'],
  ])('追加に失敗したとき %s を表示し、入力を保持して再試行できる', async (_case, response, message) => {
    visibleStudent('山田太郎')
    fetchMock.mockResolvedValueOnce(response)
    fetchMock.mockResolvedValueOnce(jsonResponse(201, { tags: [{ id: 4, tag_name: '即戦力' }] }))
    render(<StudentDetailContent userId={5} />)

    const input = await screen.findByRole('textbox', { name: 'タグを追加' })
    fireEvent.change(input, { target: { value: '即戦力' } })
    fireEvent.click(screen.getByRole('button', { name: '追加' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(input).toHaveValue('即戦力')
    expect(input).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: '追加' }))
    expect(await screen.findByText('即戦力')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it.each([
    ['成功後', jsonResponse(201, { tags: [{ id: 4, tag_name: '即戦力' }] }), ''],
    ['失敗後', jsonResponse(401, { error: 'Unauthorized' }), '即戦力'],
  ])('入力欄から送信し、%s にフォーカスを戻す', async (_case, response, value) => {
    visibleStudent('山田太郎')
    const pending = Promise.withResolvers<ReturnType<typeof jsonResponse>>()
    fetchMock.mockReturnValueOnce(pending.promise)
    render(<StudentDetailContent userId={5} />)

    const input = await screen.findByRole<HTMLInputElement>('textbox', { name: 'タグを追加' })
    act(() => input.focus())
    fireEvent.change(input, { target: { value: '即戦力' } })
    act(() => {
      fireEvent.submit(input.form!)
      // 無効化でブラウザがフォーカスを外す挙動を、jsdom では明示的に起こす。
      input.blur()
    })
    expect(input).toBeDisabled()
    expect(input).not.toHaveFocus()

    await act(async () => pending.resolve(response))
    expect(input).toBeEnabled()
    expect(input).toHaveFocus()
    expect(input).toHaveValue(value)
  })

  it('追加の応答待ちに別のボタンへ移したフォーカスを保持する', async () => {
    visibleStudent('山田太郎')
    const pending = Promise.withResolvers<ReturnType<typeof jsonResponse>>()
    fetchMock.mockReturnValueOnce(pending.promise)
    render(<StudentDetailContent userId={5} />)

    const input = await screen.findByRole<HTMLInputElement>('textbox', { name: 'タグを追加' })
    const scout = screen.getByRole('button', { name: 'スカウトする' })
    act(() => input.focus())
    fireEvent.change(input, { target: { value: '即戦力' } })
    fireEvent.submit(input.form!)
    act(() => scout.focus())

    await act(async () => pending.resolve(jsonResponse(201, { tags: [] })))
    expect(input).toBeEnabled()
    expect(scout).toHaveFocus()
  })

  it('同じタグの削除を連続操作しても1回だけ要求する', async () => {
    visibleStudent('山田太郎', [existingTag])
    const pending = Promise.withResolvers<ReturnType<typeof jsonResponse>>()
    fetchMock.mockReturnValue(pending.promise)
    render(<StudentDetailContent userId={5} />)

    const chip = await screen.findByRole('button', { name: '面接予定' })
    act(() => {
      fireEvent.keyUp(chip, { key: 'Delete' })
      fireEvent.keyUp(chip, { key: 'Delete' })
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock).toHaveBeenLastCalledWith('/api/company-portal/students/5/tags/3', expect.objectContaining({
      method: 'DELETE',
    }))

    pending.resolve(jsonResponse(204))
    expect(await screen.findByText('タグはまだありません')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'タグを追加' })).toBeEnabled()
  })

  it('通信が切れても入力欄を再び使え、タグ名を保持する', async () => {
    visibleStudent('山田太郎')
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    render(<StudentDetailContent userId={5} />)

    const input = await screen.findByRole('textbox', { name: 'タグを追加' })
    expect(input).toHaveAttribute('maxlength', '64')
    const maxLengthTag = 'あ'.repeat(64)
    fireEvent.change(input, { target: { value: maxLengthTag } })
    const add = screen.getByRole('button', { name: '追加' })
    fireEvent.click(add)

    expect(await screen.findByRole('alert')).toHaveTextContent('タグの追加に失敗しました')
    expect(input).toBeEnabled()
    expect(input).toHaveValue(maxLengthTag)
    expect(add).toBeEnabled()
  })

  it('応答本文が止まってもタイムアウトで追加を再試行できる', async () => {
    visibleStudent('山田太郎')
    fetchMock.mockImplementationOnce((_url: string, init: RequestInit) => ({
      ok: false,
      status: 403,
      json: () => new Promise((_, reject) => {
        init.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), { once: true })
      }),
    }))
    render(<StudentDetailContent userId={5} />)
    const input = await screen.findByRole('textbox', { name: 'タグを追加' })
    fireEvent.change(input, { target: { value: '即戦力' } })

    jest.useFakeTimers()
    try {
      await act(async () => fireEvent.click(screen.getByRole('button', { name: '追加' })))
      expect(input).toBeDisabled()
      await act(async () => jest.advanceTimersByTimeAsync(15_000))
      expect(screen.getByRole('alert')).toHaveTextContent('通信がタイムアウトしました')
      expect(input).toBeEnabled()
      expect(input).toHaveValue('即戦力')
      expect(fetchMock).toHaveBeenCalledTimes(2)
    } finally {
      jest.useRealTimers()
    }
  })

  it('破棄された詳細取得が遅れて完了しても、追加後のタグ一覧を上書きしない', async () => {
    const staleDetail = Promise.withResolvers<ReturnType<typeof jsonResponse>>()
    fetchMock.mockReturnValueOnce(staleDetail.promise)
    visibleStudent('山田太郎')
    fetchMock.mockResolvedValueOnce(jsonResponse(201, { tags: [{ id: 4, tag_name: '即戦力' }] }))
    render(<StrictMode><StudentDetailContent userId={5} /></StrictMode>)

    const input = await screen.findByRole('textbox', { name: 'タグを追加' })
    fireEvent.change(input, { target: { value: '即戦力' } })
    fireEvent.click(screen.getByRole('button', { name: '追加' }))
    expect(await screen.findByText('即戦力')).toBeInTheDocument()

    await act(async () => staleDetail.resolve(jsonResponse(200, {
      analysis: { user_id: 5, name: '山田太郎', interview_reports: [] },
      tags: [],
    })))
    expect(screen.getByText('即戦力')).toBeInTheDocument()
  })
})
