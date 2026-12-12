import type { AdminErrorMessageOptions } from './fetch'

/**
 * 企業の会社概要・技術情報の画面で、企業データの読み込みに失敗したときの文言（SOCAIAGENT-928）。
 */
export const COMPANY_LOAD_ERROR = '企業情報の取得に失敗しました'

export const COMPANY_LOAD_ERROR_OPTIONS: AdminErrorMessageOptions = {
  fallback: COMPANY_LOAD_ERROR,
  byStatus: { 403: 'この企業情報を見る権限がありません。' },
}

/** 読み直しの失敗（前に読み込めた内容を表示中）なら、表示が古いかもしれないことを添える */
export function loadErrorText(loadError: string, loaded: boolean): string {
  if (!loadError || !loaded) return loadError
  return `${loadError} 表示中の内容は最新でない可能性があります。`
}
