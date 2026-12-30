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
  SuggestedRole,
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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isList(value: unknown): value is unknown[] {
  return Array.isArray(value)
}

function readString(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined
}

function readNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined
}

function readNumericValue(value: unknown): number | undefined {
  return readNumber(typeof value === 'string' ? Number(value) : value)
}

function readCompanyId(value: unknown): string | undefined {
  const number = readNumber(value)
  return number ? String(number) : readString(value)
}

function readStrings(value: unknown): string[] {
  return isList(value) ? value.filter((entry): entry is string => typeof entry === 'string') : []
}

/** GET /api/chat/recommendations の応答から画面で使う値。 */
interface RecommendationsResponse {
  companies: Company[]
  isProvisional: boolean
  preference: PreferenceSummary | null
  diagnosisSummary: string | null
  evaluatedCategories: number | null
  minMatchedAxisCount: number | null
  diagnosisConfidence: number | null
  emptyReason: string | null
  diagnostics: Record<string, unknown> | undefined
}

export function parseRecommendationsResponse(raw: unknown): RecommendationsResponse {
  if (!isRecord(raw) || (raw.recommendations != null && !isList(raw.recommendations))) {
    throw new Error('企業データの形式が正しくありません')
  }
  const companies = (raw.recommendations ?? []).map(mapRecommendationToCompany)
  return {
    companies,
    isProvisional: raw.is_provisional === true,
    preference: parsePreferenceSummary(raw.preference),
    diagnosisSummary: readString(raw.diagnosis_summary)?.trim() || null,
    evaluatedCategories: readNumericValue(raw.evaluated_categories) ?? null,
    minMatchedAxisCount: readNumericValue(raw.min_matched_axis_count) ?? null,
    diagnosisConfidence: readNumericValue(raw.diagnosis_confidence) ?? null,
    emptyReason: companies.length === 0 ? readString(raw.reason) ?? 'matching_results_empty' : null,
    diagnostics: isRecord(raw.diagnostics) ? raw.diagnostics : undefined,
  }
}

/**
 * recommendations API の1件を画面用 Company に変換する。
 * 既存のフォールバック値・フィールド優先順位を維持する。
 */
export function mapRecommendationToCompany(rec: unknown, index: number): Company {
  if (!isRecord(rec)) throw new Error('企業データの形式が正しくありません')
  return {
    id: readCompanyId(rec.id) ?? readCompanyId(rec.ID) ?? String(index + 1),
    matchId: readNumber(rec.match_id) || undefined,
    name: readString(rec.category_name) ?? readString(rec.name) ?? `企業 ${index + 1}`,
    // 業種・所在地が無い企業を既定値で埋めない。埋めると希望の条件を満たすように見える（SOCAIAGENT-850）
    industry: readString(rec.industry) ?? '',
    jobTitle: readString(rec.job_title),
    location: readString(rec.location) ?? '',
    employees: readString(rec.employees) ?? '未定',
    description: readString(rec.reason) ?? '詳細情報は準備中です',
    matchScore: readNumericValue(rec.score) ?? 0,
    matchedAxisCount: readNumber(rec.matched_axis_count),
    isReference: rec.is_reference === true,
    fitNote: readString(rec.fit_note),
    jobMatched: rec.job_matched === true,
    preferenceTier: toPreferenceTier(rec.preference_tier),
    preferenceChecks: toPreferenceChecks(rec.preference_checks),
    feedback: rec.feedback === 'fit' || rec.feedback === 'unfit' ? rec.feedback : undefined,
    tags: readStrings(rec.tags),
    techStack: readStrings(rec.tech_stack),
    categoryScores: normalizeCategoryScores(rec.category_scores),
    isFavorited: rec.is_favorited === true,
    isApplied: rec.is_applied === true,
    applicationId: readNumber(rec.application_id) || undefined,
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
  if (!isList(raw)) return undefined
  const checks: PreferenceCheck[] = []
  for (const c of raw) {
    if (!isRecord(c)) continue
    const item = PREFERENCE_ITEMS.find((v) => v === c.item)
    const status = PREFERENCE_STATUSES.find((v) => v === c.status)
    if (item && status && typeof c.text === 'string' && c.text) checks.push({ item, status, text: c.text })
  }
  return checks.length > 0 ? checks : undefined
}

/** recommendations API の preference（本人の希望）。無ければ null（希望で並べていない） */
export function parsePreferenceSummary(raw: unknown): PreferenceSummary | null {
  if (!isRecord(raw)) return null
  const job = readString(raw.job)
  return {
    ...(job ? { job } : {}),
    industries: readStrings(raw.industries).filter(Boolean),
    prefectures: readStrings(raw.prefectures).filter(Boolean),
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
export function normalizeCategoryScores(raw: unknown): CategoryScores | undefined {
  if (!isRecord(raw)) return undefined
  const keys = Object.keys(CATEGORY_SCORE_LABELS) as (keyof CategoryScores)[]
  const normalized = {} as CategoryScores
  for (const key of keys) {
    normalized[key] = readNumericValue(raw[key]) ?? 0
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
export function mapAnalysisScores(raw: unknown): AnalysisScores {
  const scores = isRecord(raw) ? raw : {}
  return {
    job: Math.round((readNumericValue(scores.job_score) ?? 0) * 100),
    interest: Math.round((readNumericValue(scores.interest_score) ?? 0) * 100),
    aptitude: Math.round((readNumericValue(scores.aptitude_score) ?? 0) * 100),
    future: Math.round((readNumericValue(scores.future_score) ?? 0) * 100),
  }
}

/** GET /api/chat/analysis の応答から画面で使う値。 */
interface AnalysisResponse {
  jobSuitabilityComment: string
  suggestedRoles: SuggestedRole[]
  scoreComment: string
  scores: AnalysisScores | null
}

function isSuggestedRole(raw: unknown): raw is SuggestedRole {
  return isRecord(raw) && typeof raw.title === 'string' && typeof raw.reason === 'string'
}

export function parseAnalysisResponse(raw: unknown): AnalysisResponse {
  if (!isRecord(raw)) throw new Error('分析データの形式が正しくありません')
  return {
    jobSuitabilityComment: readString(raw.job_suitability_comment) ?? '',
    suggestedRoles: isList(raw.suggested_roles) ? raw.suggested_roles.filter(isSuggestedRole) : [],
    scoreComment: readString(raw.score_comment) ?? '',
    scores: isRecord(raw.scores) ? mapAnalysisScores(raw.scores) : null,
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

const MSG_OFFLINE = '通信できませんでした。接続を確認して、もう一度お試しください。'
const JAPANESE_TEXT = /[\u3040-\u30ff\u4e00-\u9fff]/
const CONNECTION_FAILURE = /Failed to (fetch|connect to backend)/
const MAX_SERVER_MESSAGE_LENGTH = 200

/** サーバーの文言が日本語で短ければそのまま使う（英語や長文は既定文に置き換える） */
function japaneseServerMessage(body: string | undefined): string | undefined {
  return body && JAPANESE_TEXT.test(body) && body.length <= MAX_SERVER_MESSAGE_LENGTH ? body : undefined
}

export interface FailureMessage {
  message: string
  actionHref?: string
  actionLabel?: string
}

/**
 * 応募 API の失敗を、次にできることがわかる日本語にする。
 * status=null は fetch 自体が失敗した（通信断）とき。
 */
export function applyFailureMessage(status: number | null, body: string | undefined): FailureMessage {
  if (status === null) return { message: MSG_OFFLINE }
  if (status === 409 || body === 'duplicate_active_application') {
    return {
      message: 'この企業にはすでに応募しています。選考管理で状況を確認できます。',
      actionHref: '/applications',
      actionLabel: '選考管理を見る',
    }
  }
  const japanese = japaneseServerMessage(body)
  if (status === 404 || (status === 400 && !japanese)) {
    return { message: '推薦結果が更新されたため応募できませんでした。画面を再読み込みしてからもう一度お試しください。' }
  }
  return { message: japanese ?? '応募できませんでした。時間をおいてもう一度お試しください。' }
}

/** 分析レポートのメール送信の失敗を日本語にする（sendAnalysisReport が投げた例外を受け取る） */
export function emailFailureMessage(err: unknown): string {
  if (err instanceof TypeError || (err instanceof Error && CONNECTION_FAILURE.test(err.message))) return MSG_OFFLINE
  return japaneseServerMessage(err instanceof Error ? err.message : undefined)
    ?? 'メールを送信できませんでした。時間をおいてもう一度お試しください。'
}
