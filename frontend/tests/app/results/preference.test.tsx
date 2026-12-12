/**
 * @jest-environment jsdom
 */
import { render, screen, within } from '@testing-library/react'
import ResultsListView from '@/app/results/components/ResultsListView'
import type { Company } from '@/app/results/types'
import { groupByPreferenceTier, mapRecommendationToCompany, parsePreferenceSummary } from '@/app/results/utils'

// 推薦を希望の段（SOCAIAGENT-850）で並べたときの表示。企業名・値は架空の例。
function company(id: number, tier: number | undefined, checks: unknown = undefined) {
  return mapRecommendationToCompany(
    { id, match_id: id, category_name: `サンプル${id}社`, score: 70, preference_tier: tier, preference_checks: checks },
    id - 1,
  )
}

describe('希望の段（API の形を画面の形に）', () => {
  it('段と理由は知っている値だけ持つ', () => {
    const c = company(1, 1, [
      { item: 'location', status: 'unmet', text: '勤務地: 大阪府（希望は東京都）' },
      { item: 'x', status: 'met', text: '読めない' },
      { item: 'job', status: 'bad', text: '読めない' },
    ])
    expect(c.preferenceTier).toBe(1)
    expect(c.preferenceChecks).toEqual([{ item: 'location', status: 'unmet', text: '勤務地: 大阪府（希望は東京都）' }])
    expect(company(2, 0).preferenceTier).toBeUndefined()
    expect(company(3, 9).preferenceTier).toBeUndefined()
  })

  it('希望の要約は、無ければ null', () => {
    expect(parsePreferenceSummary(undefined)).toBeNull()
    expect(parsePreferenceSummary({ job: 'Webエンジニア', prefectures: ['東京都'] })).toEqual({
      job: 'Webエンジニア', industries: [], prefectures: ['東京都'],
    })
  })

  it('段ごとに分ける（並びは API のまま）。段が無ければ分けない', () => {
    const groups = groupByPreferenceTier([company(1, 3), company(2, 3), company(3, 2), company(4, 1)])
    expect(groups?.map((g) => [g.tier, g.companies.map((c) => c.id)])).toEqual([
      [3, ['1', '2']], [2, ['3']], [1, ['4']],
    ])
    expect(groupByPreferenceTier([company(1, undefined)])).toBeNull()
    // 段の無い行（計算が希望より前など）を条件外に入れない
    expect(groupByPreferenceTier([company(1, 3), company(2, 0)])?.map((g) => [g.tier, g.companies.map((c) => c.id)])).toEqual([
      [3, ['1']], [null, ['2']],
    ])
  })
})

describe('結果一覧（案A: 段ごとの見出し、理由と志向の近さを別の欄）', () => {
  beforeEach(() => {
    window.matchMedia = ((query: string) => ({
      matches: query.includes('min-width'),
      media: query, addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {}, onchange: null, dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia
  })
  const noop = () => {}
  function renderList(companies: Company[], preference = parsePreferenceSummary({ job: 'Webエンジニア', prefectures: ['東京都'] })) {
    return render(
      <ResultsListView
        companies={companies} preference={preference} favoriteCompanies={[]} favoritesLoading={false} favoritesError={null}
        onRetryFavorites={noop} isProvisional={false} analysisScores={null} scoreComment="" analysisError={null} onRetryAnalysis={noop}
        jobSuitabilityComment="" suggestedRoles={[]} emailSending={false} favoritingId={null} applyingId={null}
        snackbar={{ open: false, message: '', severity: 'success' }} isGuestUser={false} applyEnabled onCloseSnackbar={noop}
        onBack={noop} onReset={noop} onSendEmail={noop} onSelectCompany={noop} onToggleFavorite={noop} onUnfavoriteCompany={noop}
        onApply={noop} onNavigate={noop}
      />,
    )
  }

  it('希望の要約と、段の見出しを出す。条件外も消さない', () => {
    renderList([
      company(1, 3, [{ item: 'location', status: 'met', text: '勤務地: 東京都' }]),
      company(2, 2, [{ item: 'industry', status: 'unknown', text: '分野: 企業の情報がないため確かめられない' }]),
      company(3, 1, [{ item: 'location', status: 'unmet', text: '勤務地: 大阪府（希望は東京都）' }]),
    ])
    expect(screen.getByText(/あなたの希望: Webエンジニア ／ 東京都/)).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '希望に合う企業' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '希望を確かめられない企業' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'ここから下は希望の条件外' })).toBeInTheDocument()
    // 段の見出し（h2）の下なので、企業名は h3
    expect(screen.getByRole('heading', { level: 3, name: 'サンプル3社' })).toBeInTheDocument()
    // 件数は表示件数（上位10社）と誤解されるので出さない
    expect(screen.queryByText(/社）/)).toBeNull()
  })

  it('見出しの無い組（段の無い行）の企業名は h2 にし、見出しのレベルを飛ばさない', () => {
    renderList([company(1, 0), company(2, 3)])
    expect(screen.getByRole('heading', { level: 2, name: 'サンプル1社' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 3, name: 'サンプル2社' })).toBeInTheDocument()
  })

  it('「希望に合う理由」と「志向の近さ」を別の欄にし、状態を記号と文で示す（色だけにしない）', () => {
    renderList([company(3, 1, [{ item: 'location', status: 'unmet', text: '勤務地: 大阪府（希望は東京都）' }])])
    const reasons = screen.getByRole('list', { name: '希望に合う理由' })
    const item = within(reasons).getByRole('listitem')
    expect(item).toHaveTextContent('✕')
    expect(item).toHaveTextContent('合わない')
    expect(item).toHaveTextContent('勤務地: 大阪府（希望は東京都）')
    expect(screen.getByText('志向の近さ')).toBeInTheDocument()
  })

  it('希望で並べていなければ、従来の一覧のまま', () => {
    renderList([company(1, undefined)], null)
    expect(screen.queryByText(/あなたの希望/)).toBeNull()
    expect(screen.queryByRole('heading', { name: /希望に合う企業/ })).toBeNull()
    expect(screen.queryByText('志向の近さ')).toBeNull()
  })
})
