/**
 * マッチング結果ページ向けの純粋ヘルパー（React state 非依存）。
 */
import type { CapitalRelation } from '@/lib/company/data'
import type {
  AnalysisScores,
  CategoryScores,
  Company,
  PreferenceCheck,
  PreferenceSummary,
  PreferenceTier,
  RecommendationsDiagnostics,
} from './types'

/** カテゴリスコアの表示ラベル（キー順は UI と一致させる） */
export const CATEGORY_SCORE_LABELS: Record<keyof CategoryScores, string> = {
  technical: '技術力',
  teamwork: 'チームワーク',
  leadership: 'リーダーシップ',
  creativity: '創造性',
  stability: '安定志向',
  growth: '成長意欲',
  work_life: 'ワークライフ',
  challenge: '挑戦意欲',
  detail: '緻密さ',
  communication: 'コミュニケーション',
}

/**
 * recommendations API の1件を画面用 Company に変換する。
 * 既存のフォールバック値・フィールド優先順位を維持する。
 */
export function mapRecommendationToCompany(
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- API レスポンスの緩い形を許容
  rec: any,
  index: number,
): Company {
  return {
    id: String(rec.id || rec.ID || index + 1),
    matchId: rec.match_id || undefined,
    name: rec.category_name || rec.name || `企業 ${index + 1}`,
    // 業種・所在地が無い企業を既定値で埋めない。埋めると希望の条件を満たすように見える（SOCAIAGENT-850）
    industry: rec.industry || '',
    jobTitle: rec.job_title || undefined,
    location: rec.location || '',
    employees: rec.employees || '未定',
    description: rec.reason || '詳細情報は準備中です',
    matchScore: rec.score || 0,
    matchedAxisCount: rec.matched_axis_count,
    isReference: rec.is_reference === true,
    fitNote: rec.fit_note || undefined,
    jobMatched: rec.job_matched === true,
    preferenceTier: toPreferenceTier(rec.preference_tier),
    preferenceChecks: toPreferenceChecks(rec.preference_checks),
    feedback: rec.feedback === 'fit' || rec.feedback === 'unfit' ? rec.feedback : undefined,
    tags: rec.tags || [],
    techStack: rec.tech_stack || [],
    categoryScores: normalizeCategoryScores(rec.category_scores),
    isFavorited: rec.is_favorited || false,
    isApplied: rec.is_applied || false,
    applicationId: rec.application_id || undefined,
  }
}

/** 業種の表示。無ければ「業種の情報なし」（既定値で埋めない） */
export function industryLabel(company: Pick<Company, 'industry'>): string {
  return company.industry || '業種の情報なし'
}

/** 所在地の表示。無ければ「所在地の情報なし」（既定値で埋めない） */
export function locationLabel(company: Pick<Company, 'location'>): string {
  return company.location || '所在地の情報なし'
}

function toPreferenceTier(raw: unknown): PreferenceTier | undefined {
  return raw === 1 || raw === 2 || raw === 3 ? raw : undefined
}

const PREFERENCE_ITEMS: readonly PreferenceCheck['item'][] = ['job', 'industry', 'location']
const PREFERENCE_STATUSES: readonly PreferenceCheck['status'][] = ['met', 'unknown', 'unmet']

/** 「希望に合う理由」。知っている項目・状態で、文があるものだけ持つ */
function toPreferenceChecks(raw: unknown): PreferenceCheck[] | undefined {
  if (!Array.isArray(raw)) return undefined
  const checks: PreferenceCheck[] = []
  for (const c of raw as Array<Record<string, unknown>>) {
    const item = PREFERENCE_ITEMS.find((v) => v === c?.item)
    const status = PREFERENCE_STATUSES.find((v) => v === c?.status)
    if (item && status && typeof c.text === 'string' && c.text) checks.push({ item, status, text: c.text })
  }
  return checks.length > 0 ? checks : undefined
}

const stringList = (raw: unknown): string[] =>
  Array.isArray(raw) ? raw.filter((v): v is string => typeof v === 'string' && v !== '') : []

/** recommendations API の preference（本人の希望）。無ければ null（希望で並べていない） */
export function parsePreferenceSummary(raw: unknown): PreferenceSummary | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  return {
    ...(typeof r.job === 'string' && r.job ? { job: r.job } : {}),
    industries: stringList(r.industries),
    prefectures: stringList(r.prefectures),
  }
}

/**
 * 推薦を段ごとに分ける（並びは API のまま）。段の付いた推薦が無ければ null。
 * 段の無い行（tier は null）は条件外に入れず、見出しの無い組にする。
 */
export function groupByPreferenceTier(companies: Company[]): { tier: PreferenceTier | null; companies: Company[] }[] | null {
  if (!companies.some((c) => c.preferenceTier !== undefined)) return null
  const groups: { tier: PreferenceTier | null; companies: Company[] }[] = []
  for (const c of companies) {
    const tier = c.preferenceTier ?? null
    const last = groups[groups.length - 1]
    if (last && last.tier === tier) last.companies.push(c)
    else groups.push({ tier, companies: [c] })
  }
  return groups
}

/** 部分オブジェクトの category_scores を 0 埋めする */
export function normalizeCategoryScores(
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- API レスポンス
  raw: any,
): CategoryScores | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const keys = Object.keys(CATEGORY_SCORE_LABELS) as (keyof CategoryScores)[]
  const normalized = {} as CategoryScores
  for (const key of keys) {
    const value = Number(raw[key])
    normalized[key] = Number.isFinite(value) ? value : 0
  }
  return normalized
}

/** 推薦が空のときの、主な次の操作（#2220）。chat: 診断チャットを続ける / reload: ページを読み込み直す */
export type EmptyRecommendationsAction = 'chat' | 'reload'

/**
 * 推薦が空のときの主な次の操作。根拠が足りないときは診断を続けるのが次の一歩。
 * それ以外（診断直後の計算待ち・企業側のデータ不足）は、少し待って読み込み直す。
 */
export function emptyRecommendationsAction(reason?: string): EmptyRecommendationsAction {
  return reason === 'insufficient_user_scores' ? 'chat' : 'reload'
}

/**
 * 推薦が空のときのユーザー向けメッセージ（なぜ無いか・次にすること）を組み立てる。
 * 何が無いか（「おすすめ企業がまだありません」）は、表示側の見出しで言う（#2220）。
 */
export function buildEmptyRecommendationsMessage(
  reason?: string,
  diagnostics?: RecommendationsDiagnostics | null,
): string {
  let message =
    '診断を終えた直後は、計算に数秒かかります。少し待ってから読み込み直してください。診断の途中なら、診断チャットを続けてください。'
  if (reason === 'insufficient_user_scores') {
    message = '判定結果を出すための回答の根拠が足りません。診断チャットで質問に答えると、おすすめ企業が並びます。'
  } else if (reason === 'insufficient_company_data') {
    message = '現在、公開済みの企業データがありません。管理者が企業情報を公開するまでお待ちください。'
  } else if (reason === 'insufficient_company_profiles') {
    // 企業は公開済み。足りないのは重視度プロファイルなので、公開を促す案内を出さない（#1380）
    message =
      '公開中の企業に重視度プロファイルが未設定のため、マッチングできませんでした。管理者がプロファイルを生成するまでお待ちください。'
  }
  if (diagnostics) {
    // 内部指標はエンドユーザー向け文言に混在させず、調査用にconsoleへ出力するのみに留める
    console.debug('[results] empty recommendations diagnostics', diagnostics)
  }
  return message
}

/**
 * カテゴリスコアを降順ソートし、上位 N 件を返す。
 */
export function getTopCategoryScores(
  scores: CategoryScores,
  limit = 3,
): { label: string; score: number }[] {
  return (Object.keys(CATEGORY_SCORE_LABELS) as (keyof CategoryScores)[])
    .map((key) => ({ label: CATEGORY_SCORE_LABELS[key], score: Number(scores[key]) || 0 }))
    .sort((a, b) => b.score - a.score)
    .slice(0, limit)
}

/**
 * analysis API の scores を画面表示用（百分率）に変換する。
 */
export function mapAnalysisScores(
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- API レスポンスの緩い形を許容
  scores: any,
): AnalysisScores {
  return {
    job: Math.round((scores.job_score || 0) * 100),
    interest: Math.round((scores.interest_score || 0) * 100),
    aptitude: Math.round((scores.aptitude_score || 0) * 100),
    future: Math.round((scores.future_score || 0) * 100),
  }
}

/**
 * 面接練習ページへのクエリ文字列を組み立てる。
 */
export function buildInterviewQuery(company: Pick<Company, 'id' | 'name' | 'industry'>): string {
  const params = new URLSearchParams({ company_id: company.id, company_name: company.name })
  // 業種が無い企業は付けない（企業詳細からの導線と揃える）
  if (company.industry) params.set('industry', company.industry)
  return params.toString()
}

/**
 * ES添削・リライトページへのクエリ文字列を組み立てる（企業名プリフィル用）。
 */
export function buildEsRewriteQuery(company: Pick<Company, 'name'>): string {
  const params = new URLSearchParams({ company_name: company.name })
  return params.toString()
}

/**
 * 関係図用の関連企業 ID 集合を算出する（純粋）。
 */
export function collectRelatedCompanyIds(
  companyId: number,
  type: 'capital' | 'business',
  relations: CapitalRelation[],
): Set<number> {
  const relatedIds = new Set([companyId])

  relations.forEach((rel) => {
    if (type === 'capital' && rel.relation_type.startsWith('capital')) {
      if (rel.parent_id === companyId || rel.child_id === companyId) {
        if (rel.parent_id) relatedIds.add(rel.parent_id)
        if (rel.child_id) relatedIds.add(rel.child_id)
      }
    } else if (type === 'business' && rel.relation_type.startsWith('business')) {
      if (rel.from_id === companyId || rel.to_id === companyId) {
        if (rel.from_id === companyId && rel.to_id) relatedIds.add(rel.to_id)
        if (rel.to_id === companyId && rel.from_id) relatedIds.add(rel.from_id)
      }
    }
  })

  return relatedIds
}

/**
 * 関係データから企業名を解決する（純粋）。
 */
export function resolveCompanyNameFromRelations(
  id: number,
  relations: CapitalRelation[],
): string {
  for (const rel of relations) {
    if (rel.parent?.id === id) return rel.parent.name
    if (rel.child?.id === id) return rel.child.name
    if (rel.from?.id === id) return rel.from.name
    if (rel.to?.id === id) return rel.to.name
  }
  return `企業 ${id}`
}
