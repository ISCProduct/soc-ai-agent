import { authService } from '@/lib/auth'

/** 技術のマスターと、学生の技術の3段階自己評価（SOCAIAGENT-920）。 */

export type TechnologyCategory = 'language' | 'framework' | 'database' | 'cloud' | 'tool'
export type TechnologyLevel = 1 | 2 | 3

export type Technology = { id: number; name: string; category: TechnologyCategory }
export type UserTechnology = {
  technology_id: number
  name: string
  category: TechnologyCategory
  level: TechnologyLevel
}

export const TECHNOLOGY_CATEGORY_LABELS: Record<TechnologyCategory, string> = {
  language: '言語',
  framework: 'フレームワーク・ライブラリ',
  database: 'データベース',
  cloud: 'クラウド',
  tool: 'ツール・環境',
}

/**
 * 3段階の定義。自己評価のばらつきを減らすため、行動で書く。
 * 学生の登録画面と企業向けの表示で同じ文言を使う（企業向けには「自己評価」と添える）。変えるときは両方に効く。
 */
export const TECHNOLOGY_LEVELS: ReadonlyArray<{ level: TechnologyLevel; label: string; description: string }> = [
  { level: 1, label: '学習で触った', description: '授業・教材・チュートリアルで使ったことがある' },
  { level: 2, label: '自分で作品を作れる', description: '調べながら、自分ひとりで動くものを作れる' },
  { level: 3, label: '人に教えられる・実務で使った', description: '使い方を人に教えられる、またはアルバイト・インターンなどの実務で使った' },
]

const MY_ENDPOINT = '/api/bff/users/me/technologies'

type ErrorBody = { error?: string }

async function readItems<T>(res: Response, fallback: string): Promise<T[]> {
  if (!res.ok) {
    let message = fallback
    // 422 は入力の誤り。サーバーの文言（例: レベルは1〜3で指定してください）をそのまま見せる。
    if (res.status === 422) {
      const body: ErrorBody = await res.json().catch(() => ({}))
      if (body.error) message = body.error
    }
    throw new Error(message)
  }
  const body: { items?: T[] } = await res.json()
  return body.items ?? []
}

export async function fetchMyTechnologies(): Promise<UserTechnology[]> {
  const res = await fetch(MY_ENDPOINT, { headers: authService.getUserFetchHeaders() })
  return readItems<UserTechnology>(res, '登録した技術を取得できませんでした')
}

export async function searchTechnologies(q: string, signal?: AbortSignal): Promise<Technology[]> {
  const params = new URLSearchParams({ q, limit: '20' })
  const res = await fetch(`/api/bff/technologies?${params}`, { headers: authService.getUserFetchHeaders(), signal })
  return readItems<Technology>(res, '技術の候補を取得できませんでした')
}

export async function saveMyTechnologies(
  items: ReadonlyArray<{ technology_id: number; level: TechnologyLevel }>,
): Promise<UserTechnology[]> {
  const res = await fetch(MY_ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
    body: JSON.stringify(items),
  })
  return readItems<UserTechnology>(res, '保存できませんでした。時間をおいて、もう一度お試しください。')
}
