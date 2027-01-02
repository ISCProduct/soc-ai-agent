/** @jest-environment jsdom */
import { useState, type ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { Edge } from 'reactflow'
import CompanyDiagram from '@/components/diagram/CompanyDiagram'
import CorrelationDiagram from '@/components/diagram/CorrelationDiagram'
import CompanyRelationGraph from '@/components/admin/CompanyRelationGraph'
import CompanyRelationDiagram from '@/app/results/components/CompanyRelationDiagram'
import { describeRelationEdge, type RelationEdgeData } from '@/components/diagram/RelationTextList'
import { fetchCompanyMarketInfo, fetchCompanyRelations, type CapitalRelation } from '@/lib/company/data'

// 図の描画ライブラリは jsdom で動かないため、線のラベルだけを文字で出す代わりに置き換える
jest.mock('reactflow', () => {
  const Flow = ({ nodes, edges, children }: { nodes?: { style?: object }[]; edges: Edge[]; children?: ReactNode }) => <div>
    <pre data-testid="flow-paint">{JSON.stringify({ nodes: (nodes ?? []).map((n) => n.style), edges: edges.map((e) => [e.style, e.markerEnd]) })}</pre>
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
  // 抜粋があるので比率は出すが、URL がスクリプトなのでリンクは作らない
  // 未確認の行の資料名は、種別名を先に付けないと別の資料を名乗れてしまう
  { id: 4, parent_id: 1, child_id: 5, relation_type: 'capital_subsidiary', ratio: 40, description: '', ...evidence, source_type: 'company_ir', source_url: 'https://example.com/ir', source_title: '有価証券報告書（金融庁 EDINET）', verification_status: 'unverified', parent: { id: 1, name: '架空HD' }, child: { id: 5, name: '架空アプリ' } },
  { id: 3, parent_id: 1, child_id: 4, relation_type: 'capital_subsidiary', ratio: 30, description: '', ...evidence, source_url: 'javascript:alert(1)', source_title: '架空 危険な資料', source_excerpt: '所有割合 30%', parent: { id: 1, name: '架空HD' }, child: { id: 4, name: '架空ネット' } },
]
const businessRelation = { id: 9, parent_id: 0, child_id: 0, from_id: 1, to_id: 2, relation_type: 'business_partner', description: '合成の取引', parent: { id: 1, name: '架空HD' }, child: { id: 2, name: '架空ソフト' } } as CapitalRelation
const sourcedText = '架空HD → 架空ソフト：子会社、架空HDの保有割合 100%（2026年6月30日時点・公式資料）'

beforeAll(() => {
  window.matchMedia = jest.fn((query: string) => ({ matches: false, media: query, onchange: null, addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn() }))
})
beforeEach(() => {
  jest.mocked(fetchCompanyRelations).mockResolvedValue([...relations, businessRelation])
  jest.mocked(fetchCompanyMarketInfo).mockResolvedValue([])
})

async function expectRatioWiring() {
  const labels = await screen.findByRole('list', { name: '線のラベル' })
  await waitFor(() => expect(labels.textContent).toContain('100%'))
  expect(labels.textContent).not.toContain('80%')
  expect(screen.getByText(sourcedText)).toBeInTheDocument()
  expect(screen.queryByText(/80%/)).not.toBeInTheDocument()
  // 出典をたどれる。スクリプトURLの出典はリンクにしない
  const link = screen.getByRole('link', { name: /出典: 架空HD 招集通知/ })
  expect(link).toHaveAttribute('href', 'https://example.com/report')
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  expect(screen.getByText(/架空HDの保有割合 30%/)).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: /危険な資料/ })).not.toBeInTheDocument()
  expect(screen.getByRole('link', { name: /^出典: 企業のIR『有価証券報告書（金融庁 EDINET）』/ })).toHaveAttribute('href', 'https://example.com/ir')
  expect(screen.getAllByRole('link')).toHaveLength(2)
}

test('企業詳細の資本関係図: 出典のある比率だけを線と文章の一覧に出す', async () => {
  render(<CompanyDiagram companyId={1} diagramType="capital" />)
  await expectRatioWiring()
})
test('企業詳細の図の一覧は、長くなった文が読めるよう高さの上限を広げる', async () => {
  render(<CompanyDiagram companyId={1} diagramType="capital" />)
  expect(await screen.findByRole('region', { name: /関係の一覧/ })).toHaveStyle({ maxHeight: '400px' })
})
test('結果画面の図: 凡例で数字の意味を示し、文章の一覧に比率と出典リンクを出す', async () => {
  render(<CompanyRelationDiagram companyId="1" type="capital" relations={relations} marketInfo={[]} loading={false} error={null} />)
  expect(screen.getByText('数字: 出典のある保有割合')).toBeInTheDocument()
  await expectRatioWiring()
  expect(screen.getByRole('region', { name: /関係の一覧/ })).toHaveStyle({ maxHeight: '400px' })
})
test.each([['capital', '資本関係の図'], ['business', '取引・協力関係の図']] as const)('結果画面の図（%s）: 凡例は固定高さの図の枠の外に置き、図→一覧の順に重ならず並べる', (type, label) => {
  render(<CompanyRelationDiagram companyId="1" type={type} relations={[...relations, businessRelation]} marketInfo={[]} loading={false} error={null} />)
  const frame = screen.getByRole('group', { name: `${label}。図の下の一覧でも同じ内容を確認できます` })
  const legend = screen.getByRole('region', { name: /凡例/ })
  const listButton = screen.getByRole('button', { name: /関係の一覧を閉じる/ })
  // 凡例の行数が増えても図の高さを食わないよう、図の枠は図だけを持ち、凡例は枠の前に置く
  expect(frame).not.toContainElement(legend)
  expect(frame).toContainElement(screen.getByRole('list', { name: '線のラベル' }))
  expect(legend.compareDocumentPosition(frame) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(frame.compareDocumentPosition(listButton) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(frame).not.toContainElement(listButton)
  // 凡例と図だけを固定高さの箱で包まない（凡例・図・一覧は同じ親に並ぶ）
  expect(frame.parentElement).toContainElement(legend)
  expect(frame.parentElement).toContainElement(listButton)
})
test('相関図（一覧つき）: 出典のある比率だけを線と文章の一覧に出す', async () => {
  render(<CorrelationDiagram initialCompanyId={1} />)
  await expectRatioWiring()
})
test('管理画面の関係グラフ: 出典項目の無い比率は出さず、出典があれば出す', async () => {
  const graph = { company_id: 1, nodes: [{ id: 1, name: '架空HD', is_listed: false, is_focus: true }, { id: 2, name: '架空ソフト', is_listed: false, is_focus: false }, { id: 3, name: '架空データ', is_listed: false, is_focus: false }],
    capital_edges: [{ parent_id: 1, child_id: 2, relation_type: 'capital_subsidiary', ratio: 100, ...evidence }, { parent_id: 1, child_id: 3, relation_type: 'capital_subsidiary', ratio: 80 }] }
  global.fetch = jest.fn().mockResolvedValue({ ok: true, status: 200, text: async () => JSON.stringify(graph) })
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
test.each(['capital', 'business'] as const)('関係の一覧は最初から開いていて、押すと閉じる（企業詳細の図・%s）', async (diagramType) => {
  render(<CompanyDiagram companyId={1} diagramType={diagramType} />)
  const toggle = await screen.findByRole('button', { name: /関係の一覧を閉じる/ })
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByRole('region', { name: /関係の一覧/ })).toBeInTheDocument()
  fireEvent.click(toggle)
  expect(screen.queryByRole('region', { name: /関係の一覧/ })).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: /関係を一覧で見る/ })).toHaveAttribute('aria-expanded', 'false')
})

test('企業詳細の図の凡例は図の上の1か所にあり、資本関係と取引・協力関係で中身が分かれる', async () => {
  const { unmount } = render(<CompanyDiagram companyId={1} diagramType="capital" />)
  const capital = await screen.findByRole('region', { name: /凡例/ })
  expect(capital).toHaveTextContent('実線: 子会社')
  expect(capital).toHaveTextContent('破線: 関連会社')
  expect(capital).toHaveTextContent('数字: 出典のある保有割合')
  expect(capital).toHaveTextContent('太枠: 表示中の企業')
  expect(capital).not.toHaveTextContent(/黄色|青線|灰色/)
  expect(screen.getAllByRole('region', { name: /凡例/ })).toHaveLength(1)
  unmount()
  render(<CompanyDiagram companyId={1} diagramType="business" />)
  const business = await screen.findByRole('region', { name: /凡例/ })
  expect(business).toHaveTextContent('線: 取引')
  expect(business).toHaveTextContent('点線: 親会社からの出資')
  expect(business).not.toHaveTextContent(/黄色|青線|灰色|子会社（/)
})
test.each([['capital', 'var(--ui-ink-soft'], ['business', 'var(--ui-mark']] as const)('企業詳細の図（%s）の線・矢印・起点の枠は直書きの色ではなくトークンを使う', async (diagramType, edgeToken) => {
  // 取引・協力関係の辺と親会社の点線も描かれるよう、取引の関係を足す（合成データ）
  jest.mocked(fetchCompanyRelations).mockResolvedValue([
    ...relations,
    { id: 9, parent_id: 0, child_id: 0, from_id: 1, to_id: 2, relation_type: 'business_partner', description: '合成の取引', parent: { id: 1, name: '架空HD' }, child: { id: 2, name: '架空ソフト' } } as CapitalRelation,
  ])
  render(<CompanyDiagram companyId={1} diagramType={diagramType} />)
  const painted = (await screen.findByTestId('flow-paint')).textContent ?? ''
  await waitFor(() => expect(screen.getByTestId('flow-paint').textContent).toContain(edgeToken))
  expect(screen.getByTestId('flow-paint').textContent).not.toMatch(/#(2196F3|FFC107|555|999|FFF3CD)\b/i)
  expect(screen.getByTestId('flow-paint').textContent).toContain('var(--ui-flag')
  expect(painted).toBeDefined()
})

// ---- SOCAIAGENT-1099 第1段階の続き ----
function paintedNodeBorders(): Record<string, string> {
  const painted = JSON.parse(screen.getByTestId('flow-paint').textContent ?? '{}') as { nodes: { border: string }[] }
  return Object.fromEntries(painted.nodes.map((s, i) => [String(i), s.border]))
}

test.each(['company', 'results'] as const)('太枠は起点（表示中の企業）だけ。ほかの企業は細い枠（%s）', async (screenName) => {
  if (screenName === 'company') render(<CompanyDiagram companyId={1} diagramType="capital" />)
  else render(<CompanyRelationDiagram companyId="1" type="capital" relations={relations} marketInfo={[]} loading={false} error={null} />)
  await waitFor(() => expect(Object.keys(paintedNodeBorders()).length).toBeGreaterThan(1))
  const borders = Object.values(paintedNodeBorders())
  expect(borders.filter((b) => b.startsWith('3px solid'))).toHaveLength(1)
  expect(borders.filter((b) => b.startsWith('1px solid')).length).toBe(borders.length - 1)
})

test('企業詳細と結果画面の凡例は同じ部品で、文言・構成・14pxが一致する', async () => {
  const { unmount } = render(<CompanyDiagram companyId={1} diagramType="capital" />)
  const company = await screen.findByRole('region', { name: /凡例/ })
  const companyText = company.textContent
  expect(company).toHaveStyle({ fontSize: '14px' })
  unmount()
  render(<CompanyRelationDiagram companyId="1" type="capital" relations={relations} marketInfo={[]} loading={false} error={null} />)
  const results = screen.getByRole('region', { name: /凡例/ })
  expect(results.textContent).toBe(companyText)
  expect(results).toHaveStyle({ fontSize: '14px' })
  expect(results).toHaveTextContent('太枠: 表示中の企業（起点）')
  expect(results).not.toHaveTextContent('子会社（実線）')
})

test.each([['capital', '資本関係'], ['business', '取引・協力関係']] as const)('関係が0件のとき、図と凡例を出さず短い説明にする（企業詳細・%s）', async (diagramType, word) => {
  render(<CompanyDiagram companyId={77} diagramType={diagramType} />)
  expect(await screen.findByText(`この企業の${word}はまだ登録されていません。`)).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: /凡例/ })).not.toBeInTheDocument()
  expect(screen.queryByTestId('flow-paint')).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /関係の一覧/ })).not.toBeInTheDocument()
})
test.each([['capital', '資本関係'], ['business', '取引・協力関係']] as const)('関係が0件のとき、図と凡例を出さず短い説明にする（結果画面・%s）', (type, word) => {
  render(<CompanyRelationDiagram companyId="77" type={type} relations={[...relations, businessRelation]} marketInfo={[]} loading={false} error={null} />)
  expect(screen.getByText(`この企業の${word}はまだ登録されていません。`)).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: /凡例/ })).not.toBeInTheDocument()
  expect(screen.queryByTestId('flow-paint')).not.toBeInTheDocument()
})
