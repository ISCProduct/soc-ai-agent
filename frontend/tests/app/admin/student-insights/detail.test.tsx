/**
 * @jest-environment jsdom
 */
import { render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/student-insights/[id]/page-content'

const mockSearchParams = { value: new URLSearchParams('') }

jest.mock('next/navigation', () => ({
  useSearchParams: () => mockSearchParams.value,
}))

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

const originalFetch = global.fetch
let fetchMock: jest.Mock

function jsonResponse(body: unknown, status = 200) {
  return { ok: status < 400, status, text: async () => JSON.stringify(body) }
}

describe('学生個別画面 (#1531)', () => {
  beforeEach(() => {
    fetchMock = jest.fn().mockResolvedValueOnce(jsonResponse({ restricted: true, schools: [] }))
    global.fetch = fetchMock
    mockSearchParams.value = new URLSearchParams('')
  })
  afterEach(() => {
    global.fetch = originalFetch
  })

  // 担当校ありの教員が school_id 無しで直リンクを開くと、以前はスピナーが
  // 回り続けて何も説明が出なかった（復帰手段も画面に無い）。
  it('担当校が指定されていなければ理由を出す（スピナーのまま止まらない）', async () => {
    render(<PageContent studentId="123" />)

    expect(await screen.findByText(/担当校が指定されていません/)).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: 'ES添削の履歴を読み込み中' })).not.toBeInTheDocument()
    expect(global.fetch).toHaveBeenCalledTimes(1)
  })

  it('学校アクセスを取得できない場合は案内を表示し、履歴APIを呼ばない', async () => {
    mockSearchParams.value = new URLSearchParams('school_id=101')
    global.fetch = jest.fn().mockResolvedValue(jsonResponse({ error: 'Forbidden' }, 403))
    render(<PageContent studentId="123" />)

    expect(await screen.findByRole('alert')).toHaveTextContent('学校アクセス情報を確認する権限がありません。担当の管理者に確認してください。')
    expect(screen.queryByRole('status', { name: 'ES添削の履歴を読み込み中' })).not.toBeInTheDocument()
    expect(screen.queryByText(/履歴はまだありません/)).not.toBeInTheDocument()
    expect(jest.mocked(global.fetch).mock.calls.map(([url]) => url)).toEqual(['/api/admin/me/school-access'])
  })

  // エラーと「履歴なし」を同時に出すと、教員がどちらを信じるか分からない。
  it('取得エラーのときに「履歴はまだありません」を同時に出さない', async () => {
    mockSearchParams.value = new URLSearchParams('school_id=101')
    fetchMock.mockResolvedValueOnce(jsonResponse({ error: 'この学生は担当校の所属ではありません' }, 403))

    render(<PageContent studentId="123" />)

    expect(await screen.findByRole('alert')).toHaveTextContent('この学生は担当校の所属ではありません')
    expect(screen.queryByText(/履歴はまだありません/)).not.toBeInTheDocument()
  })

  it('理由のない履歴の403では閲覧権限と確認先を案内する', async () => {
    mockSearchParams.value = new URLSearchParams('school_id=101')
    fetchMock.mockResolvedValueOnce({ ok: false, status: 403, text: async () => '' })

    render(<PageContent studentId="123" />)

    expect(await screen.findByRole('alert')).toHaveTextContent('この学生のES添削履歴を閲覧する権限がありません。担当の管理者に確認してください。')
  })

  it('履歴が空なら「履歴はまだありません」を出す', async () => {
    mockSearchParams.value = new URLSearchParams('school_id=101')
    fetchMock.mockResolvedValue(jsonResponse({ es_reviews: [] }))

    render(<PageContent studentId="123" />)

    expect(await screen.findByText(/履歴はまだありません/)).toBeInTheDocument()
  })

  it('履歴を新しい順に出し、未評価の企業適合性は出さない', async () => {
    mockSearchParams.value = new URLSearchParams('school_id=101')
    fetchMock.mockResolvedValue(jsonResponse({
      es_reviews: [
        {
          id: 2, created_at: '2026-10-02T00:00:00Z', question: '設問B', question_type: 'ガクチカ',
          specificity_score: 8, star_score: 7, length_balance_score: 6, company_fit_score: null,
          feedback: 'フィードバックB', improved_text: '', es_text: '',
        },
      ],
    }))

    render(<PageContent studentId="123" />)

    await waitFor(() => expect(screen.getByText('設問B')).toBeInTheDocument())
    expect(screen.getByText('フィードバックB')).toBeInTheDocument()
    // 未評価を 0 と出すと「低く評価された」に見える。
    expect(screen.queryByText('企業適合')).not.toBeInTheDocument()
  })
})
