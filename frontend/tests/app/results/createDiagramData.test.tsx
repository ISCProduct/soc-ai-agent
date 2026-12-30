import { createDiagramData } from '@/app/results/components/createDiagramData'
import type { CapitalRelation } from '@/lib/company/data'

// 合成データのみ（架空の社名）
const relation = (id: number, child: number, overrides: Partial<CapitalRelation> = {}): CapitalRelation => ({
  id, parent_id: 1, child_id: child, relation_type: 'capital_subsidiary', description: '',
  parent: { id: 1, name: '架空ホールディングス' }, child: { id: child, name: `架空子会社${child}` }, ...overrides,
})

test('結果画面の資本関係図は、出典のある比率だけをラベルにし、未確認は文字で添える', () => {
  const evidence = { source_type: 'edinet', source_url: 'https://example.com/yuho', source_as_of: '2026-06-30T00:00:00Z' }
  const { edges } = createDiagramData('1', 'capital', [
    relation(1, 2, { ratio: 100, ...evidence, verification_status: 'verified' }),
    relation(2, 3, { ratio: 51, ...evidence, verification_status: 'unverified' }),
    relation(3, 4, { ratio: 80 }),
  ], [])
  expect(edges.map((edge) => edge.label)).toEqual(['100%', '51%（未確認）', ''])
})

test.each(['capital', 'business'] as const)('結果画面の関係図（%s）は、線・矢印・起点の枠に直書きの色を使わず、表示設定に追従するトークンを使う', (type) => {
  const rels = type === 'capital'
    ? [relation(1, 2, { ratio: 100, source_type: 'edinet', source_url: 'https://example.com/yuho', source_as_of: '2026-06-30T00:00:00Z' })]
    : [relation(1, 2, { relation_type: 'business_partner', from_id: 1, to_id: 2, description: '合成の説明' })]
  const { nodes, edges } = createDiagramData('1', type, rels, [])
  const painted = JSON.stringify({ nodes: nodes.map((n) => n.style), edges: edges.map((e) => [e.style, e.markerEnd]) })
  expect(painted).not.toMatch(/#(2196F3|FFC107|555)/i)
  expect(painted).toContain('var(--ui-')
})
