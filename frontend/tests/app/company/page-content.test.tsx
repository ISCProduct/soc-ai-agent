/**
 * @jest-environment jsdom
 */
import { useEffect } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/company/[id]/page-content'

const mockPush = jest.fn()

jest.mock('next/navigation', () => ({
  useParams: () => ({ id: '1' }),
  useRouter: () => ({ back: jest.fn(), push: mockPush }),
}))

let mockDiagramMounts = 0

// 相関図（React Flow とデータ取得）は描かず、どの図が出ているかと作り直しの回数だけ分かる代わりの部品にする
jest.mock('next/dynamic', () => () => {
  function DiagramStub({ diagramType }: { diagramType: string }) {
    useEffect(() => {
      mockDiagramMounts += 1
    }, [])
    return <div data-testid="company-diagram">{diagramType}</div>
  }
  return DiagramStub
})

const originalFetch = global.fetch

beforeEach(() => {
  mockPush.mockClear()
  mockDiagramMounts = 0
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    if (String(input) === '/api/companies/1') {
      return { ok: true, status: 200, json: async () => ({ id: 1, name: 'サンプル株式会社' }) }
    }
    // 募集職種は無くてよい
    return { ok: false, status: 404, json: async () => ({}) }
  }) as unknown as typeof fetch
})

afterEach(() => {
  global.fetch = originalFetch
})

describe('企業ページの適合度', () => {
  it('matchScore が無いとき、0% と適合度・説明を出さない', async () => {
    render(<PageContent />)
    await screen.findByText('サンプル株式会社')
    expect(screen.queryByText('適合度')).not.toBeInTheDocument()
    expect(screen.queryByText(/計算した参考値です/)).not.toBeInTheDocument()
    expect(screen.queryByText('0%')).not.toBeInTheDocument()
  })

  // SOCAIAGENT-1012: 推薦結果・お気に入りと同じ「適合度」と呼び、参考値の説明と推薦結果への行き先を添える
  it('matchScore が数値のとき、パーセントと「適合度」・参考値の説明・推薦結果へのリンクを出す', async () => {
    global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
      if (String(input) === '/api/companies/1') {
        return { ok: true, status: 200, json: async () => ({ id: 1, name: 'サンプル株式会社', matchScore: 87 }) }
      }
      return { ok: false, status: 404, json: async () => ({}) }
    }) as unknown as typeof fetch
    render(<PageContent />)
    await screen.findByText('サンプル株式会社')
    expect(screen.getByText('87%')).toBeInTheDocument()
    expect(screen.getByText('適合度')).toBeInTheDocument()
    expect(screen.queryByText('マッチ度')).not.toBeInTheDocument()
    expect(screen.getByText('回答と希望条件から計算した参考値です。企業の良し悪しを決めるものではありません。')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '推薦結果でほかの企業と比べる' })).toHaveAttribute('href', '/results')
  })
})

describe('企業ページ（/company/[id]）の関連図タブと中身の対応', () => {
  it('各タブの aria-controls が tabpanel を指し、tabpanel の aria-labelledby が選ばれているタブを指す', async () => {
    render(<PageContent />)
    await screen.findByText('サンプル株式会社')

    const tabs = screen.getAllByRole('tab')
    expect(tabs.map((t) => t.textContent)).toEqual(['資本関係', '取引・協力関係'])
    expect(tabs[0].id).not.toBe(tabs[1].id)

    for (const tab of tabs) {
      const panelId = tab.getAttribute('aria-controls')
      expect(panelId).toBeTruthy()
      expect(document.getElementById(panelId as string)).toHaveAttribute('role', 'tabpanel')
    }

    const panel = screen.getByRole('tabpanel')
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true')
    expect(panel).toHaveAttribute('aria-labelledby', tabs[0].id)
  })

  it('タブを切り替えると中身が対応する図に替わり、tabpanel の aria-labelledby も替わる。図は作り直さない', async () => {
    render(<PageContent />)
    await screen.findByText('サンプル株式会社')
    const [capitalTab, businessTab] = screen.getAllByRole('tab')
    const panel = screen.getByRole('tabpanel')

    // 凡例は図の部品が1行で持つ。ページ側に箇条書きの凡例を重ねて置かない
    expect(panel).not.toHaveTextContent('黄色でハイライト')
    expect(screen.getByTestId('company-diagram')).toHaveTextContent('capital')

    fireEvent.click(businessTab)
    expect(businessTab).toHaveAttribute('aria-selected', 'true')
    expect(capitalTab).toHaveAttribute('aria-selected', 'false')
    expect(screen.getByRole('tabpanel')).toBe(panel)
    expect(panel).toHaveAttribute('aria-labelledby', businessTab.id)
    expect(panel).not.toHaveTextContent('青い矢印')
    expect(screen.getByTestId('company-diagram')).toHaveTextContent('business')
    // 切り替えでデータの取得と「読み込み中」がやり直しにならない
    expect(mockDiagramMounts).toBe(1)
  })
})

describe('企業ページ（/company/[id]）の法人番号未解決の表示（SOCAIAGENT-827）', () => {
  const mockCompany = (body: Record<string, unknown>) => {
    global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
      if (String(input) === '/api/companies/1') return { ok: true, status: 200, json: async () => body }
      return { ok: false, status: 404, json: async () => ({}) }
    }) as unknown as typeof fetch
  }

  it('basic_only の企業には案内を出し、「概要未登録」とは出さない', async () => {
    mockCompany({ id: 1, name: '未特定株式会社', location: '東京都', basic_only: true })
    render(<PageContent />)
    await screen.findByText('未特定株式会社')
    expect(screen.getByTestId('basic-only-notice')).toHaveTextContent('公式情報の確認中のため基本情報のみ表示しています')
    expect(screen.queryByText('概要未登録')).not.toBeInTheDocument()
  })

  it('basic_only でない企業には案内を出さない', async () => {
    mockCompany({ id: 1, name: '特定済み株式会社', corporate_number: '1234567890123', description: '紹介文' })
    render(<PageContent />)
    await screen.findByText('特定済み株式会社')
    expect(screen.queryByTestId('basic-only-notice')).not.toBeInTheDocument()
    expect(screen.getByText('紹介文')).toBeInTheDocument()
  })
})

describe('企業ページの「この企業で面接練習」', () => {
  it('企業名・業種も付けて遷移し、面接ページが企業を事前選択できる', async () => {
    global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
      if (String(input) === '/api/companies/1') {
        return { ok: true, status: 200, json: async () => ({ id: 1, name: 'A&B 株式会社', industry: 'IT・通信' }) }
      }
      return { ok: false, status: 404, json: async () => ({}) }
    }) as unknown as typeof fetch
    render(<PageContent />)
    await screen.findByText('A&B 株式会社')

    fireEvent.click(screen.getByRole('button', { name: 'この企業で面接練習' }))

    const url = new URL(mockPush.mock.calls[0][0] as string, 'http://localhost')
    expect(url.pathname).toBe('/interview')
    expect(url.searchParams.get('company_id')).toBe('1')
    expect(url.searchParams.get('company_name')).toBe('A&B 株式会社')
    expect(url.searchParams.get('industry')).toBe('IT・通信')
  })
})
