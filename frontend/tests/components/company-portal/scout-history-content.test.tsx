/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { ScoutHistoryContent } from '@/components/company-portal/ScoutHistoryContent'
import { companyScoutService } from '@/lib/company/scouts'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/scouts', () => ({
  SCOUT_STATUS_LABEL: { sent: '未読', viewed: '既読', accepted: '承諾', declined: '辞退' },
  companyScoutService: {
    listScouts: jest.fn(),
  },
}))

const listScouts = companyScoutService.listScouts as jest.Mock

describe('送信履歴タブ', () => {
  beforeEach(() => {
    listScouts.mockReset()
    listScouts.mockImplementation(async (params?: { offset?: number }) => ({
      items: [
        {
          id: (params?.offset ?? 0) + 1,
          user_id: 9,
          student_name: params?.offset ? '佐藤' : '山田',
          message: '本文',
          status: params?.offset ? 'accepted' : 'sent',
          created_at: '2026-10-02T00:00:00Z',
        },
      ],
      total: 31,
    }))
  })

  it('31件目以降は offset を付けて次ページを読む', async () => {
    render(<ScoutHistoryContent />)

    expect(await screen.findByText('氏名非公開')).toBeInTheDocument()
    expect(screen.queryByText('山田さん')).not.toBeInTheDocument()
    expect(listScouts).toHaveBeenCalledWith({ limit: 30, offset: 0 })

    fireEvent.click(screen.getByRole('button', { name: '次へ' }))

    expect(await screen.findByText('佐藤さん')).toBeInTheDocument()
    expect(listScouts).toHaveBeenLastCalledWith({ limit: 30, offset: 30 })
  })

  it('初回の取得に失敗したら、空の案内ではなくエラーを出す', async () => {
    listScouts.mockReset()
    listScouts.mockRejectedValue(new Error('通信に失敗しました'))
    render(<ScoutHistoryContent />)

    expect(await screen.findByText('通信に失敗しました')).toBeInTheDocument()
    expect(screen.queryByText('まだ送信したスカウトはありません')).not.toBeInTheDocument()
  })

  it('次ページの取得に失敗したら、件数表示は前のページのまま', async () => {
    render(<ScoutHistoryContent />)
    expect(await screen.findByText('1–30 / 31件')).toBeInTheDocument()

    listScouts.mockRejectedValueOnce(new Error('通信に失敗しました'))
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))

    expect(await screen.findByText('通信に失敗しました')).toBeInTheDocument()
    expect(screen.getByText('1–30 / 31件')).toBeInTheDocument()
  })

  it('次ページの取得に失敗したあとの「再読み込み」は、失敗した次ページを読み直す', async () => {
    render(<ScoutHistoryContent />)
    expect(await screen.findByText('1–30 / 31件')).toBeInTheDocument()

    listScouts.mockRejectedValueOnce(new Error('通信に失敗しました'))
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))
    expect(await screen.findByText('通信に失敗しました')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('31–31 / 31件')).toBeInTheDocument()
    expect(listScouts).toHaveBeenLastCalledWith({ limit: 30, offset: 30 })
  })

  // SOCAIAGENT-897: 学生がメール開示に同意したスカウトだけ連絡先を出す
  it('student_email がある行だけメールアドレスを mailto で表示する', async () => {
    listScouts.mockResolvedValueOnce({
      items: [
        { id: 1, user_id: 9, student_name: '山田', student_email: 'student-a@example.test', message: '本文', status: 'accepted', created_at: '2026-10-02T00:00:00Z' },
        { id: 2, user_id: 10, student_name: '佐藤', message: '本文', status: 'accepted', created_at: '2026-10-02T00:00:00Z' },
      ],
      total: 2,
    })
    render(<ScoutHistoryContent />)
    const link = await screen.findByRole('link', { name: 'student-a@example.test' })
    expect(link).toHaveAttribute('href', 'mailto:student-a@example.test')
    expect(screen.getAllByRole('link')).toHaveLength(1)
  })

  it('mailto のリンクはアドレスをエンコードする', async () => {
    listScouts.mockResolvedValueOnce({
      items: [
        { id: 1, user_id: 9, student_name: '山田', student_email: '学生@example.test', message: '本文', status: 'accepted', created_at: '2026-10-02T00:00:00Z' },
      ],
      total: 1,
    })
    render(<ScoutHistoryContent />)
    const link = await screen.findByRole('link', { name: '学生@example.test' })
    expect(link).toHaveAttribute('href', 'mailto:%E5%AD%A6%E7%94%9F@example.test')
  })

  it('mailto のリンクは ? や & をヘッダーとして解釈させない', async () => {
    listScouts.mockResolvedValueOnce({
      items: [
        { id: 1, user_id: 9, student_name: '山田', student_email: 'a?cc=x&b@example.test', message: '本文', status: 'accepted', created_at: '2026-10-02T00:00:00Z' },
      ],
      total: 1,
    })
    render(<ScoutHistoryContent />)
    const link = await screen.findByRole('link', { name: 'a?cc=x&b@example.test' })
    expect(link).toHaveAttribute('href', 'mailto:a%3Fcc%3Dx%26b@example.test')
  })

  it('添えた求人の名前を出す（SOCAIAGENT-1045）', async () => {
    listScouts.mockReset()
    listScouts.mockResolvedValue({
      items: [
        { id: 1, user_id: 9, message: '本文', status: 'sent', created_at: '2026-10-02T00:00:00Z', job_title: 'Webエンジニア' },
        { id: 2, user_id: 8, message: '本文2', status: 'sent', created_at: '2026-10-02T00:00:00Z' },
      ],
      total: 2,
    })
    render(<ScoutHistoryContent />)

    expect(await screen.findByText('添えた求人: Webエンジニア')).toBeInTheDocument()
    expect(screen.getAllByText(/添えた求人/)).toHaveLength(1)
  })
})
