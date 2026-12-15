/** @jest-environment jsdom */
import { useState, type ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { Edge } from 'reactflow'
import CompanyDiagram from '@/components/diagram/CompanyDiagram'
import CorrelationDiagram from '@/components/diagram/CorrelationDiagram'
import CompanyRelationGraph from '@/components/admin/CompanyRelationGraph'
import { describeRelationEdge, type RelationEdgeData } from '@/components/diagram/RelationTextList'
import { fetchCompanyMarketInfo, fetchCompanyRelations, type CapitalRelation } from '@/lib/company/data'

// 図の描画ライブラリは jsdom で動かないため、線のラベルだけを文字で出す代わりに置き換える
jest.mock('reactflow', () => {
  const Flow = ({ edges, children }: { edges: Edge[]; children?: ReactNode }) => <div>
    <ul aria-label="線のラベル">{edges.map((edge) => <li key={edge.id}>{typeof edge.label === 'string' ? edge.label : ''}</li>)}</ul>{children}
  </div>
  const useFlowState = <T,>(initial: T[]) => { const [value, set] = useState(initial); return [value, set, jest.fn()] as const }
  return { __esModule: true, default: Flow, Background: () => null, Controls: () => null, MiniMap: () => null,
    MarkerType: { ArrowClosed: 'arrowclosed' }, useNodesState: useFlowState, useEdgesState: useFlowState }
})
jest.mock('@/lib/company/data', () => ({ ...jest.requireActual('@/lib/company/data'), fetchCompanyRelations: jest.fn(), fetchCompanyMarketInfo: jest.fn() }))
jest.mock('@/lib/auth', () => ({ authService: { getAdminFetchHeaders: () => ({}) } }))

// 合成データのみ（架空の社名）
const evidence = { source_type: 'official_document', source_url: 'https://example.com/report', source_title: '架空HD 招集通知', source_as_of: '2026-06-30T00:00:00Z', verification_status: 'verified' }
const relations: CapitalRelation[] = [
  { id: 1, parent_id: 1, child_id: 2, relation_type: 'capital_subsidiary', ratio: 100, description: '', ...evidence, parent: { id: 1, name: '架空HD' }, child: { id: 2, name: '架空ソフト' } },
  { id: 2, parent_id: 1, child_id: 3, relation_type: 'capital_subsidiary', ratio: 80, description: '', parent: { id: 1, name: '架空HD' }, child: { id: 3, name: '架空データ' } },
]
const sourcedText = '架空HD → 架空ソフト：子会社、架空HDの保有割合 100%（2026年6月30日時点・公式資料）'

beforeAll(() => {
  window.matchMedia = jest.fn((query: string) => ({ matches: false, media: query, onchange: null, addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn() }))
})
beforeEach(() => {
  jest.mocked(fetchCompanyRelations).mockResolvedValue(relations)
  jest.mocked(fetchCompanyMarketInfo).mockResolvedValue([])
})

async function expectRatioWiring() {
  const labels = await screen.findByRole('list', { name: '線のラベル' })
  await waitFor(() => expect(labels.textContent).toContain('100%'))
  expect(labels.textContent).not.toContain('80%')
  fireEvent.click(screen.getByRole('button', { name: /関係を一覧で見る/ }))
  expect(screen.getByText(sourcedText)).toBeInTheDocument()
  expect(screen.queryByText(/80%/)).not.toBeInTheDocument()
}

test('企業詳細の資本関係図: 出典のある比率だけを線と文章の一覧に出す', async () => {
  render(<CompanyDiagram companyId={1} diagramType="capital" />)
  await expectRatioWiring()
})
test('相関図（一覧つき）: 出典のある比率だけを線と文章の一覧に出す', async () => {
  render(<CorrelationDiagram initialCompanyId={1} />)
  await expectRatioWiring()
})
test('管理画面の関係グラフ: 出典項目の無い比率は出さず、出典があれば出す', async () => {
  const graph = { company_id: 1, nodes: [{ id: 1, name: '架空HD', is_listed: false, is_focus: true }, { id: 2, name: '架空ソフト', is_listed: false, is_focus: false }, { id: 3, name: '架空データ', is_listed: false, is_focus: false }],
    capital_edges: [{ parent_id: 1, child_id: 2, relation_type: 'capital_subsidiary', ratio: 100, ...evidence }, { parent_id: 1, child_id: 3, relation_type: 'capital_subsidiary', ratio: 80 }] }
  global.fetch = jest.fn().mockResolvedValue({ ok: true, json: async () => graph })
  render(<CompanyRelationGraph companyId={1} />)
  const labels = await screen.findByRole('list', { name: '線のラベル' })
  expect(labels.textContent).toContain('100%')
  expect(labels.textContent).not.toContain('80%')
})
test('文章の一覧は ratioText があれば二重括弧にせず基準日・出典まで載せ、無ければ従来どおり', () => {
  const name = (id: number) => ({ 1: '架空HD', 2: '架空ソフト' }[id] ?? '')
  const edge = (data: RelationEdgeData, label = ''): Edge<RelationEdgeData> => ({ id: 'e', source: '1', target: '2', label, data })
  expect(describeRelationEdge(edge({ kind: '子会社', ratioText: '架空HDの保有割合 100%（2026年6月30日時点・公式資料）' }, '100%'), name)).toBe(sourcedText)
  expect(describeRelationEdge(edge({ kind: '取引' }, '保守契約'), name)).toBe('架空HD → 架空ソフト：取引（保守契約）')
})
