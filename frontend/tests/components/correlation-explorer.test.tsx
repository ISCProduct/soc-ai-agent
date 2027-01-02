/** @jest-environment jsdom */
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import CorrelationExplorer from '@/components/diagram/explorer/CorrelationExplorer'
import { CompanyGraph } from '@/components/diagram/explorer/CompanyGraph'
import { CompanyDetails } from '@/components/diagram/explorer/CompanyDetails'
import { fetchCorrelationCompare, fetchCorrelationMap } from '@/lib/company/correlation-map'
import { sampleMap, subsidiary } from '../fixtures/correlation-map'

jest.mock('@/lib/company/correlation-map', () => ({
  ...jest.requireActual('@/lib/company/correlation-map'), fetchCorrelationMap: jest.fn(), fetchCorrelationCompare: jest.fn(),
}))
const mockFetchMap = jest.mocked(fetchCorrelationMap)
const mockFetchCompare = jest.mocked(fetchCorrelationCompare)

test.each([
  { initial: 'capital', mode: 'business', tab: '取引・協力関係', target: 10, name: 'あおば取引先' },
  { initial: 'business', mode: 'capital', tab: '資本関係', target: 4, name: 'あおばクラウド' },
] as const)('following a company preserves the current $mode tab after switching tabs', async ({ initial, mode, tab, target, name }) => {
  const onFocus = jest.fn()
  const { rerender } = render(<CorrelationExplorer companyId={1} initialMode={initial} onFocus={onFocus} />)
  await screen.findByRole('tab', { name: tab })
  screen.getByRole('tabpanel').scrollTo = jest.fn()
  fireEvent.click(screen.getByRole('tab', { name: tab }))
  fireEvent.click(screen.getByRole('button', { name: `${name}の情報を見る` }))
  const details = await screen.findByRole('dialog', { name })
  fireEvent.click(within(details).getByRole('button', { name: 'この企業からつながりを探す' }))
  expect(onFocus).toHaveBeenCalledWith(target, mode)
  mockFetchMap.mockResolvedValue({ ...sampleMap(), focus_company_id: target })
  rerender(<CorrelationExplorer companyId={target} initialMode={mode} onFocus={onFocus} />)
  expect(await screen.findByRole('tab', { name: tab })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('button', { name: '青葉テクノロジーの情報を見る' })).toBeInTheDocument()
})

test.each([true, false])('details limit relationships and reveal comparisons on demand (mobile: %s)', async (mobile) => {
  const original = window.matchMedia
  window.matchMedia = jest.fn((query: string) => ({ matches: mobile && query.includes('max-width:599.95px'), media: query, onchange: null,
    addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn() }))
  try {
    const map = sampleMap()
    map.capital_edges.push(subsidiary(4, 7, {
      verification_status: 'verified',
      source_url: 'https://example.com/evidence',
      source_title: '企業公式資料',
      source_locator: '会社概要',
      source_excerpt: '青葉クラウドは青葉保守を子会社として紹介しています。',
      source_as_of: '2026-12-01',
    }))
    mockFetchCompare.mockResolvedValue({ focus_company_id: 1, selected_company_id: 4, focus: map.nodes[0], selected: map.nodes[3], compare_text_available: true })
    const onClose = jest.fn()
    render(<CompanyDetails node={map.nodes[3]} map={map} mode="capital" onClose={onClose} onFocus={jest.fn()} />)
    const relationships = within(screen.getByRole('heading', { name: '会社同士のつながり' }).parentElement!)
    const parentRow = relationships.getByText('青葉テクノロジー').closest('li')
    const childRow = relationships.getAllByText('あおばクラウド')[0].closest('li')
    expect(parentRow).toHaveClass('relationshipOrigin')
    expect(parentRow).toHaveTextContent('親会社')
    expect(parentRow).toHaveTextContent('起点')
    expect(childRow).toHaveClass('relationshipSelected')
    expect(childRow).toHaveTextContent('子会社')
    expect(childRow).toHaveTextContent('選択中')
    expect(relationships.queryByText('あおば保守')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '残りのつながりを見る（1件）' }))
    expect(relationships.getByText('あおば保守')).toBeInTheDocument()
    // develop（根拠の確認状態と出典）の表示が、一覧の形でも残ること
    expect(relationships.getAllByText('○ 根拠未確認').length).toBeGreaterThan(0)
    expect(relationships.queryByText('公開資料で確認済み')).not.toBeInTheDocument()
    expect(relationships.getByText('青葉クラウドは青葉保守を子会社として紹介しています。')).toBeInTheDocument()
    expect(relationships.getByRole('link', { name: '出典: 企業公式資料 / 会社概要（2026年12月1日時点）' })).toHaveAttribute('href', 'https://example.com/evidence')
    fireEvent.click(screen.getByRole('button', { name: 'つながりを折りたたむ' }))
    expect(relationships.queryByText('あおば保守')).not.toBeInTheDocument()
    const toggle = screen.getByRole('button', { name: '起点の企業と比較する' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('region', { name: '事業内容の比較' })).not.toBeInTheDocument()

    act(() => toggle.focus())
    fireEvent.click(toggle)
    expect(screen.getByRole('button', { name: '比較を閉じる' })).toBe(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const comparison = screen.getByRole('region', { name: '事業内容の比較' })
    expect(toggle).toHaveAttribute('aria-controls', comparison.id)
    expect(await within(comparison).findByRole('heading', { name: '青葉テクノロジー', level: 4 })).toBeInTheDocument()
    expect(within(comparison).getByRole('heading', { name: 'あおばクラウド', level: 4 })).toBeInTheDocument()
    expect(within(comparison).queryByText('起点の企業')).not.toBeInTheDocument()
    expect(within(comparison).queryByText('選択中の企業')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(screen.getByRole('button', { name: '起点の企業と比較する' })).toBe(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveFocus()
    expect(screen.queryByRole('region', { name: '事業内容の比較' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '閉じる' })).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
  } finally { window.matchMedia = original }
})
test('business details retain verification and source evidence', () => {
  const map = sampleMap()
  map.business_edges[0] = { ...map.business_edges[0], verification_status: 'verified', source_title: '企業公式資料', source_url: 'https://example.com/business', source_excerpt: '共同の保守業務' }
  map.business_edges.push({ ...map.business_edges[0], id: 2, from_id: 2, verification_status: 'legacy', source_title: undefined, source_url: undefined, source_excerpt: undefined })
  render(<CompanyDetails node={map.nodes[0]} map={map} mode="business" onClose={jest.fn()} onFocus={jest.fn()} />)
  expect(screen.queryByText('公開資料で確認済み')).not.toBeInTheDocument()
  expect(screen.getByText('○ 根拠未確認')).toBeInTheDocument()
  expect(screen.getByText('共同の保守業務')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '出典: 企業公式資料' })).toHaveAttribute('href', 'https://example.com/business')
})

test('a capital graph without relations keeps the origin', () => {
  const map = sampleMap()
  map.capital_edges = []
  map.business_edges = []
  render(<CompanyGraph map={map} mode="capital" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={null} />)
  expect(screen.getByRole('button', { name: '青葉テクノロジーの情報を見る（起点）' })).toBeInTheDocument()
  expect(screen.queryByText(/まだ登録されていません/)).not.toBeInTheDocument()
})
test.each([
  [false, false, 'この企業に直接つながる取引・協力先は、現在登録されていません'],
  [false, true, 'この企業に直接つながる取引・協力先は、現在登録されていません'],
  [true, false, 'この相関図で表示できる取引・協力先はありません'],
  [true, true, 'この相関図で表示できる取引・協力先はありません'],
  [undefined, false, 'この相関図で表示できる取引・協力先はありません'],
])('an empty business graph explains zero displayable partners (registered: %s, truncated: %s)', (registered, truncated, notice) => {
  const map = sampleMap()
  map.business_edges = []
  map.meta = { ...map.meta, has_registered_business_partners: registered, truncated }
  render(<CompanyGraph map={map} mode="business" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={null} />)
  expect(screen.getByRole('button', { name: '青葉テクノロジーの情報を見る（起点）' })).toBeInTheDocument()
  expect(screen.getByRole('status')).toHaveTextContent(notice)
})
beforeEach(() => {
  mockFetchMap.mockReset().mockResolvedValue(sampleMap())
  mockFetchCompare.mockReset().mockImplementation(async (focus, selected) => ({
    focus_company_id: focus, selected_company_id: selected, compare_text_available: false,
    focus: sampleMap().nodes.find((node) => node.id === focus)!, selected: sampleMap().nodes.find((node) => node.id === selected)!,
  }))
})
test('shows the business limit only on the business tab', async () => {
  const map = sampleMap()
  map.meta.business_truncated = true
  mockFetchMap.mockResolvedValue(map)
  render(<CorrelationExplorer companyId={1} initialMode="business" onFocus={jest.fn()} />)
  expect(await screen.findByText('表示上限のため一部の取引・協力先を省略しています。')).toBeInTheDocument()
  screen.getByRole('tabpanel').scrollTo = jest.fn()
  fireEvent.click(screen.getByRole('tab', { name: '資本関係' }))
  expect(screen.queryByText('表示上限のため一部の取引・協力先を省略しています。')).not.toBeInTheDocument()
})

test('keeps the parent, initially shows four subsidiaries and expands without losing existing cards', async () => {
  render(<CorrelationExplorer companyId={1} onFocus={jest.fn()} />)
  expect(await screen.findByRole('button', { name: '青葉ホールディングスの情報を見る' })).toBeInTheDocument()
  expect(screen.getByRole('group', { name: '親会社' })).toBeInTheDocument()
  expect(screen.getByText('親会社として登録')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'あおば保守の情報を見る' })).not.toBeInTheDocument()
  const originalCard = screen.getByRole('button', { name: 'あおばアプリの情報を見る' })
  expect(screen.getByText('直接つながる子会社：5社中4社を表示')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '残り1社を見る' }))
  expect(screen.getByRole('button', { name: 'あおば保守の情報を見る' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'あおばアプリの情報を見る' })).toBe(originalCard)
  expect(screen.getByText('直接つながる子会社：5社中5社を表示')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '表示を少なくする' }))
  expect(screen.queryByRole('button', { name: 'あおば保守の情報を見る' })).not.toBeInTheDocument()
  expect(screen.getByText('直接つながる子会社：5社中4社を表示')).toBeInTheDocument()
})
test('a tag finds a folded grandchild and clearing restores the diagram', async () => {
  render(<CorrelationExplorer companyId={1} onFocus={jest.fn()} />)
  const tag = await screen.findByRole('button', { name: 'クラウド' })
  expect(screen.queryByRole('button', { name: '東日本クラウドの情報を見る' })).not.toBeInTheDocument()
  fireEvent.click(tag)
  expect(screen.getByRole('button', { name: '東日本クラウドの情報を見る' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: '企業を一覧で見る' })).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'あおばクラウドの情報を見る' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'あおばアプリの情報を見る' })).not.toBeInTheDocument()
  const grandchild = screen.getByRole('button', { name: '東日本クラウドの情報を見る' }).closest('li')!
  expect(grandchild).toHaveAttribute('data-edge-from', '4')
  expect(grandchild).toHaveAttribute('data-edge-to', '9')
  expect(grandchild.parentElement!.closest('li')).toHaveAttribute('data-edge-from', '1')
  expect(screen.getByRole('button', { name: '拡大表示' })).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'すべて' }))
  expect(screen.queryByRole('button', { name: '東日本クラウドの情報を見る' })).not.toBeInTheDocument()
})

test('mobile shows every direct company without a count toggle in either relationship mode', async () => {
  const original = window.matchMedia
  window.matchMedia = jest.fn((query: string) => ({
    matches: query.includes('max-width:599.95px'), media: query, onchange: null,
    addListener: jest.fn(), removeListener: jest.fn(), addEventListener: jest.fn(), removeEventListener: jest.fn(), dispatchEvent: jest.fn(),
  }))
  try {
    const map = sampleMap()
    map.business_edges = [3, 4, 5, 6, 7].map((id) => ({ ...map.business_edges[0], id, from_id: 1, to_id: id }))
    mockFetchMap.mockResolvedValue(map)
    render(<CorrelationExplorer companyId={1} onFocus={jest.fn()} />)
    await screen.findByRole('tabpanel')
    screen.getByRole('tabpanel').scrollTo = jest.fn()
    expect(screen.getByRole('button', { name: 'あおば保守の情報を見る' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /残り.*社を見る|表示を少なくする/ })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: '取引・協力関係' }))
    expect(screen.getByRole('button', { name: 'あおば保守の情報を見る' })).toBeInTheDocument()
    expect(screen.queryByText(/直接つながる/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /残り.*社を見る|表示を少なくする/ })).not.toBeInTheDocument()
  } finally {
    window.matchMedia = original
  }
})
test('mobile details explain the relationship, compare actual businesses and retain the details link', async () => {
  render(<CorrelationExplorer companyId={1} onFocus={jest.fn()} />)
  fireEvent.click(await screen.findByRole('button', { name: 'あおばクラウドの情報を見る' }))
  const sheet = await screen.findByRole('dialog')
  expect(within(sheet).getAllByText(/内容は未登録/)).toHaveLength(2)
  fireEvent.click(within(sheet).getByRole('button', { name: '起点の企業と比較する' }))
  expect(await within(sheet).findByRole('heading', { name: '青葉テクノロジー', level: 4 })).toBeInTheDocument()
  expect(within(sheet).getByRole('link', { name: '企業詳細を見る' })).toHaveAttribute('href', '/company/4')
  const ai = within(sheet).getByRole('button', { name: 'AIに質問する' })
  expect(ai).toBeEnabled()
  expect(screen.queryByLabelText('質問')).not.toBeInTheDocument()
  fireEvent.click(ai)
  const notice = await screen.findByRole('dialog', { name: '企業研究AI' })
  expect(within(notice).getByLabelText('質問')).toBeVisible()
  expect(within(notice).getByRole('button', { name: '質問する' })).toBeDisabled()
  expect(screen.getAllByRole('dialog')).toHaveLength(1)
  expect(within(notice).queryByRole('link', { name: '企業詳細を見る' })).not.toBeInTheDocument()
  expect(within(notice).getByRole('heading', { name: '企業研究AI' })).toHaveFocus()
  expect(within(sheet).queryByText('100%')).not.toBeInTheDocument()
  fireEvent.click(within(notice).getByRole('button', { name: '閉じる' }))
})

test('filtered graphs preserve upstream edge direction and terminate cycles', () => {
  const map = sampleMap()
  map.capital_edges.push(subsidiary(9, 1))
  render(<CompanyGraph map={map} mode="capital" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={[map.nodes[1], map.nodes[8]]} />)
  const parent = screen.getByRole('button', { name: '青葉ホールディングスの情報を見る' }).closest('li')!
  expect(parent).toHaveAttribute('data-edge-from', '2')
  expect(parent).toHaveAttribute('data-edge-to', '1')
  expect(parent).toHaveClass('reverseArrow')
  expect(screen.getAllByRole('button', { name: '青葉テクノロジーの情報を見る（起点）' })).toHaveLength(1)
  expect(screen.getAllByRole('button', { name: '東日本クラウドの情報を見る' })).toHaveLength(1)
})

test('filtered business graphs connect matches without inventing a direction', () => {
  const map = sampleMap()
  render(<CompanyGraph map={map} mode="business" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={[map.nodes[9]]} />)
  const partner = screen.getByRole('button', { name: 'あおば取引先の情報を見る' }).closest('li')!
  expect(partner).toHaveAttribute('data-edge-from', '10')
  expect(partner).toHaveAttribute('data-edge-to', '1')
  expect(partner).toHaveClass('undirected')
  expect(screen.queryByRole('button', { name: 'あおばアプリの情報を見る' })).not.toBeInTheDocument()
})
test('failed requests expose retry and a late response cannot replace a new origin', async () => {
  mockFetchMap.mockRejectedValueOnce(new Error('読み込み失敗'))
  const { rerender } = render(<CorrelationExplorer companyId={1} onFocus={jest.fn()} />)
  fireEvent.click(await screen.findByRole('button', { name: '再試行' }))
  await screen.findByRole('button', { name: /青葉テクノロジーの情報を見る/ })
  let complete: ((value: ReturnType<typeof sampleMap>) => void) | undefined
  mockFetchMap.mockImplementationOnce(() => new Promise((resolve) => { complete = resolve }))
  rerender(<CorrelationExplorer companyId={3} onFocus={jest.fn()} />)
  mockFetchMap.mockResolvedValueOnce({ ...sampleMap(), focus_company_id: 4 })
  rerender(<CorrelationExplorer companyId={4} onFocus={jest.fn()} />)
  await screen.findByRole('button', { name: 'あおばクラウドの情報を見る（起点）' })
  await act(async () => complete?.({ ...sampleMap(), focus_company_id: 3 }))
  expect(screen.getByRole('button', { name: 'あおばクラウドの情報を見る（起点）' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'あおばアプリの情報を見る（起点）' })).not.toBeInTheDocument()
})
test('cyclic data does not expand recursively into the origin', () => {
  const map = sampleMap()
  map.capital_edges.push(subsidiary(4, 1))
  render(<CompanyGraph map={map} mode="capital" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={null} />)
  fireEvent.click(screen.getByRole('button', { name: '子会社1社を見る' }))
  expect(screen.getByRole('button', { name: '東日本クラウドの情報を見る' })).toBeInTheDocument()
  expect(screen.getAllByRole('button', { name: /青葉テクノロジーの情報を見る/ })).toHaveLength(1)
})

describe('保有割合の表示（SOCAIAGENT-1003）', () => {
  const evidence = { ratio: 100, source_type: 'edinet', source_title: '架空 有価証券報告書 第10期', source_url: 'https://example.com/yuho', source_excerpt: '議決権の所有割合 100%', source_as_of: '2026-06-30', verification_status: 'verified' }
  function mapWithRatios() {
    const map = sampleMap()
    map.capital_edges = map.capital_edges.map((edge) => {
      if (edge.parent_id === 1 && edge.child_id === 3) return { ...edge, ...evidence }
      if (edge.parent_id === 2 && edge.child_id === 1) return { ...edge, ...evidence, ratio: 60, verification_status: 'unverified' }
      if (edge.parent_id === 1 && edge.child_id === 4) return { ...edge, ratio: 80 } // 出典なし
      if (edge.parent_id === 1 && edge.child_id === 8) return { ...edge, ...evidence, ratio: 30, source_type: 'press_release' }
      return edge
    })
    return map
  }
  const graph = (map: ReturnType<typeof sampleMap>, filtered: ReturnType<typeof sampleMap>['nodes'] | null = null) =>
    render(<CompanyGraph map={map} mode="capital" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all={false} filtered={filtered} />)
  test('カードが表す線の保有割合を、持つ側の社名・基準日・出典つきで表示し、読み上げにも含める', () => {
    graph(mapWithRatios())
    expect(screen.getByRole('button', { name: 'あおばアプリの情報を見る' })).toHaveAccessibleDescription('青葉テクノロジーの保有割合 100%（2026年6月30日時点・有価証券報告書）')
    expect(screen.getByRole('button', { name: '青葉ホールディングスの情報を見る' })).toHaveAccessibleDescription('青葉ホールディングスの保有割合 60%（2026年6月30日時点・有価証券報告書・未確認）')
    expect(screen.getByRole('button', { name: 'あおば共同事業の情報を見る' })).toHaveAccessibleDescription('青葉テクノロジーの保有割合 30%（2026年6月30日時点・プレスリリース）')
    expect(screen.getByRole('button', { name: 'あおばクラウドの情報を見る' })).not.toHaveAttribute('aria-describedby')
    expect(screen.queryByText(/80%/)).not.toBeInTheDocument()
  })
  test('逆向き・別種類の線の比率を、親会社のカードに付けない', () => {
    const map = sampleMap() // 2→1 の子会社関係には比率なし
    map.capital_edges.push({ ...subsidiary(1, 2, { relation_type: 'capital_affiliate', relation_label: '関連会社' }), ...evidence, ratio: 15 })
    graph(map)
    const [parentCard, affiliateCard] = screen.getAllByRole('button', { name: '青葉ホールディングスの情報を見る' })
    expect(within(parentCard).queryByText(/15%/)).not.toBeInTheDocument()
    expect(parentCard).not.toHaveAttribute('aria-describedby')
    expect(affiliateCard).toHaveAccessibleDescription('青葉テクノロジーの保有割合 15%（2026年6月30日時点・有価証券報告書）')
  })
  test('子会社の向きが逆のデータでも、子会社カードに他の線の比率を付けない', () => {
    const map = sampleMap() // 1→3 の子会社関係には比率なし
    map.capital_edges.push({ ...subsidiary(3, 1, { relation_type: 'capital_affiliate', relation_label: '関連会社' }), ...evidence, ratio: 20 })
    graph(map)
    const [childCard, affiliateCard] = screen.getAllByRole('button', { name: 'あおばアプリの情報を見る' })
    expect(within(childCard).queryByText(/20%/)).not.toBeInTheDocument()
    expect(childCard).not.toHaveAttribute('aria-describedby')
    expect(within(affiliateCard).getByText('あおばアプリの保有割合 20%（2026年6月30日時点・有価証券報告書）')).toBeInTheDocument()
  })
  test('同じ種類で向きだけが逆の線の比率を、親会社のカードに付けない', () => {
    const map = sampleMap() // 2→1 の子会社関係には比率なし。矛盾する 1→2 の子会社関係を先頭に置く
    map.capital_edges.unshift({ ...subsidiary(1, 2), ...evidence, ratio: 15 })
    render(<CompanyGraph map={map} mode="capital" selectedId={null} onSelect={jest.fn()} onFocus={jest.fn()} all filtered={null} />)
    const cards = screen.getAllByRole('button', { name: '青葉ホールディングスの情報を見る' })
    expect(within(cards[0]).queryByText(/15%/)).not.toBeInTheDocument()
    expect(cards.at(-1)).toHaveAccessibleDescription('青葉テクノロジーの保有割合 15%（2026年6月30日時点・有価証券報告書）')
  })
  test('絞り込み表示でも、出典のある比率だけを表示する', () => {
    const map = mapWithRatios()
    graph(map, [map.nodes[2], map.nodes[3]])
    expect(screen.getByRole('button', { name: 'あおばアプリの情報を見る' })).toHaveAccessibleDescription('青葉テクノロジーの保有割合 100%（2026年6月30日時点・有価証券報告書）')
    expect(screen.queryByText(/80%/)).not.toBeInTheDocument()
  })
  test('企業の詳細に保有割合（資料名つき）と出典リンクを表示し、出典の無い比率は出さない', () => {
    const map = mapWithRatios()
    render(<CompanyDetails node={map.nodes[0]} map={map} mode="capital" onClose={jest.fn()} onFocus={jest.fn()} />)
    expect(screen.getByText('青葉ホールディングスの保有割合 60%（2026年6月30日時点・有価証券報告書『架空 有価証券報告書 第10期』・未確認）')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '出典: 有価証券報告書『架空 有価証券報告書 第10期』（2026年6月30日時点）' })).toHaveAttribute('rel', 'noopener noreferrer')
    fireEvent.click(screen.getByRole('button', { name: /残りのつながりを見る/ }))
    expect(screen.getByText('青葉テクノロジーの保有割合 100%（2026年6月30日時点・架空 有価証券報告書 第10期）')).toBeInTheDocument()
    const links = screen.getAllByRole('link', { name: '出典: 架空 有価証券報告書 第10期（2026年6月30日時点）' })
    expect(links[0]).toHaveAttribute('href', 'https://example.com/yuho')
    expect(links[0]).toHaveAttribute('rel', 'noopener noreferrer')
    expect(screen.queryByText(/80%/)).not.toBeInTheDocument()
  })
  test('取引関係の詳細でも、未確認の出典は種別名を先に付け、確認済みは資料名のまま', () => {
    const map = sampleMap()
    const link = { source_url: 'https://example.com/ir', source_title: '有価証券報告書（金融庁 EDINET）', source_as_of: '2026-06-30' }
    map.business_edges = [{ ...map.business_edges[0], ...link, source_type: 'company_ir', verification_status: 'unverified' },
      { ...map.business_edges[0], id: 2, ...link, source_type: 'company_ir', verification_status: 'verified' }]
    render(<CompanyDetails node={map.nodes[0]} map={map} mode="business" onClose={jest.fn()} onFocus={jest.fn()} />)
    expect(screen.getByRole('link', { name: '出典: 企業のIR『有価証券報告書（金融庁 EDINET）』（2026年6月30日時点）' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '出典: 有価証券報告書（金融庁 EDINET）（2026年6月30日時点）' })).toBeInTheDocument()
  })
})

test('根拠未確認の行には「(出所: …)」を出さず、確認済みの行は本文をそのまま出す', () => {
  const map = sampleMap()
  map.business_edges[0] = { ...map.business_edges[0], verification_status: 'unverified', description: '共同の保守業務（出所: 公開情報）', description_known: true }
  map.business_edges.push({ ...map.business_edges[0], id: 2, from_id: 2, verification_status: 'verified', description: '資材の調達（出所: 公開情報）' })
  render(<CompanyDetails node={map.nodes[0]} map={map} mode="business" onClose={jest.fn()} onFocus={jest.fn()} />)
  expect(screen.getByText('○ 根拠未確認')).toBeInTheDocument()
  expect(screen.getByText('共同の保守業務')).toBeInTheDocument()
  expect(screen.queryByText(/共同の保守業務.*出所/)).not.toBeInTheDocument()
  expect(screen.getByText('資材の調達（出所: 公開情報）')).toBeInTheDocument()
})
