/**
 * 面接機能向けのヘルパー（React state 非依存。単体テストしやすい境界）。
 */
import type { InterviewCompany } from './types'

async function fetchCompaniesByName(name: string): Promise<InterviewCompany[]> {
  const params = new URLSearchParams({ limit: '20', offset: '0', name })
  const res = await fetch(`/api/companies?${params}`, { cache: 'no-store' })
  if (!res.ok) return []
  const data = await res.json()
  return Array.isArray(data?.companies) ? data.companies : []
}

/**
 * DB 登録企業と企業名が一致すれば id を解決する。
 * 未登録・検索失敗時は `id=0` のまま名前だけ返す（#567）。
 * `load` に面接画面の一覧取得を渡すと、同じ検索語の取得を共有する（SOCAIAGENT-1032）。
 */
export async function resolveCompanyByName(
  name: string,
  fallback?: Partial<InterviewCompany>,
  load: (name: string) => Promise<InterviewCompany[]> = fetchCompaniesByName,
): Promise<InterviewCompany> {
  const trimmed = name.trim()
  if (!trimmed) {
    return { id: 0, name: '', ...fallback }
  }
  try {
    const exact = (await load(trimmed)).find((c) => c.name === trimmed)
    if (exact) {
      return { ...exact, ...fallback, id: exact.id, name: exact.name }
    }
  } catch {
    // ignore — 解決失敗時は id=0
  }
  return { id: 0, name: trimmed, ...fallback }
}

/**
 * 非同期の企業名解決結果を既存選択へ安全にマージする。
 * - 選択名が変わっている（stale）→ 無視
 * - 既に正の id があるのに resolved が id:0 → 正の id を潰さない
 * - 登録企業に解決できたら確定（provisional を外す）。解決できないうちは入力中の仮選択のまま（SOCAIAGENT-1030）
 */
export function mergeResolvedCompany(
  prev: InterviewCompany | null,
  expectedName: string,
  resolved: InterviewCompany,
): InterviewCompany | null {
  if (!prev || prev.name !== expectedName) return prev
  if (prev.id > 0 && resolved.id === 0) return prev
  return { ...resolved, provisional: resolved.id === 0 && prev.provisional ? true : undefined }
}

/**
 * 面接官の性別を面接ごとに交互に切り替える。
 * localStorage のカウンタを進め、偶数目は female / 奇数目は male。
 */
export function getNextAvatarGender(): 'male' | 'female' {
  try {
    const key = 'interview_avatar_index'
    // 壊れた値(NaN)でも交互が止まらないよう 0 に戻す
    const next = (Number(localStorage.getItem(key)) || 0) + 1
    localStorage.setItem(key, String(next))
    return next % 2 === 0 ? 'female' : 'male'
  } catch {
    return 'male'
  }
}

/**
 * start-turn / turn に渡す企業情報テキストを組み立てる。
 */
export function buildCompanyInfo(company: InterviewCompany | null | undefined): string {
  return [
    company?.description,
    company?.main_business,
    company?.culture && `企業文化: ${company.culture}`,
    company?.work_style && `働き方: ${company.work_style}`,
    company?.welfare_details && `福利厚生: ${company.welfare_details}`,
  ].filter(Boolean).join(' / ')
}
