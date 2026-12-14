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
})
