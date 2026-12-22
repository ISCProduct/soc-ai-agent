/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import ApplicationsPage from '@/app/applications/page-content'

jest.mock('next/navigation', () => {
  const router = { push: jest.fn(), replace: jest.fn(), back: jest.fn() }
  return {
    useRouter: () => router,
    useSearchParams: () => new URLSearchParams(),
    usePathname: () => '/applications',
  }
})

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, is_guest: false }),
    getUserFetchHeaders: () => ({}),
  },
}))

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

function mockApplications(applications: unknown[]) {
  global.fetch = jest.fn(async (url: string) => ({
    ok: true,
    status: 200,
    json: async () => url === '/api/bff/resume-shares' ? [] : { applications, total: applications.length },
  })) as unknown as typeof fetch
}

const future = new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString()
const past = new Date(Date.now() - 24 * 60 * 60 * 1000).toISOString()

function app(interviews: unknown[]) {
  return {
    id: 3,
    company_id: 10,
    company_name: '株式会社サンプル',
    company_industry: 'IT',
    match_id: 1,
    status: 'interview_scheduled',
    notes: '',
    applied_at: null,
    status_updated_at: null,
    interviews,
  }
}

it('取り消す共有を識別でき、再共有できないことを確認してから操作する', async () => {
  const fetchMock = jest.fn(async (url: string) => ({
    ok: true,
    status: 200,
    json: async () => url === '/api/bff/resume-shares' ? [
      { id: 1, company_name: 'デモ株式会社', filename: '履歴書.pdf', shared_at: '2026-12-18T00:00:00Z' },
    ] : { applications: [], total: 0 },
  }))
  global.fetch = fetchMock as unknown as typeof fetch
  render(<ApplicationsPage />)
  fireEvent.click(await screen.findByRole('button', { name: 'デモ株式会社への履歴書.pdfの共有を取り消す' }))
  const dialog = await screen.findByRole('dialog', { name: '履歴書の共有を取り消しますか' })
  expect(dialog).toHaveTextContent('同じ応募やスカウトから再共有することはできません')
  fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
  expect(fetchMock).not.toHaveBeenCalledWith('/api/bff/resume-shares/1', expect.anything())
})

// 本選考の面接の予定と参加ボタン（SOCAIAGENT-911）
describe('学生の面接の予定', () => {
  it('これからの面接には参加ボタンを出し、面接リンクを新しいタブで開く', async () => {
    mockApplications([
      app([{ id: 1, application_id: 3, stage: 'first', scheduled_at: future, meeting_provider: 'zoom', meeting_url: 'https://zoom.us/j/123', created_at: past }]),
    ])
    render(<ApplicationsPage />)

    const join = await screen.findByRole('link', { name: /株式会社サンプルの一次面接に参加する/ })
    expect(screen.getByRole('link', { name: 'ホームへ戻る' })).toHaveAttribute('href', '/')
    expect(join).toHaveAttribute('href', 'https://zoom.us/j/123')
    expect(join).toHaveAttribute('target', '_blank')
    expect(join).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('プロバイダの正規ホストでないリンクは開けるようにしない', async () => {
    mockApplications([
      app([{ id: 1, application_id: 3, stage: 'first', scheduled_at: future, meeting_provider: 'zoom', meeting_url: 'https://example.com/j/123', created_at: past }]),
    ])
    render(<ApplicationsPage />)

    expect(await screen.findByText(/面接リンクを確認できません/)).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /参加する/ })).not.toBeInTheDocument()
  })

  it('開始から少し過ぎた面接（面接中）にも参加できる', async () => {
    const started = new Date(Date.now() - 10 * 60 * 1000).toISOString()
    mockApplications([
      app([{ id: 1, application_id: 3, stage: 'final', scheduled_at: started, meeting_provider: 'meet', meeting_url: 'https://meet.google.com/abc-defg-hij', created_at: past }]),
    ])
    render(<ApplicationsPage />)

    expect(await screen.findByRole('link', { name: /株式会社サンプルの最終面接に参加する/ })).toBeInTheDocument()
  })

  it('終わった面接は終了と表示し、参加ボタンは出さない', async () => {
    mockApplications([
      app([{ id: 1, application_id: 3, stage: 'second', scheduled_at: past, meeting_provider: 'meet', meeting_url: 'https://meet.google.com/abc-defg-hij', created_at: past }]),
    ])
    render(<ApplicationsPage />)

    expect(await screen.findByText('終了しました')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /参加する/ })).not.toBeInTheDocument()
  })
})
