import type { AdminErrorMessageOptions } from './fetch'

/**
 * 企業の会社概要・技術情報の画面で、企業データの読み込みに失敗したときの文言（SOCAIAGENT-928）。
 */
export const COMPANY_LOAD_ERROR = '企業情報の取得に失敗しました'

/** サーバー障害（500）・ゲートウェイ（502/503/504）は英語の本文が返るため、日本語の文言に差し替える */
const serverErrorByStatus = (message: string) => ({ 500: message, 502: message, 503: message, 504: message })

export const COMPANY_LOAD_ERROR_OPTIONS: AdminErrorMessageOptions = {
  fallback: COMPANY_LOAD_ERROR,
  byStatus: {
    403: 'この企業情報を見る権限がありません。',
    // 削除済み・存在しない企業は英語の「company not found」が返る
    404: 'この企業は見つかりませんでした。企業一覧から選び直してください。',
    ...serverErrorByStatus('企業情報の取得に失敗しました。時間をおいて再度お試しください。'),
  },
}

/** 手入力の保存の失敗 */
export const COMPANY_SAVE_ERROR = '保存に失敗しました'

export const COMPANY_SAVE_ERROR_OPTIONS: AdminErrorMessageOptions = {
  fallback: COMPANY_SAVE_ERROR,
  byStatus: {
    // 公開状態の変更はシステム管理者のみ。英語の「platform admin only」が返る
    403: 'この企業情報を保存する権限がありません。',
    ...serverErrorByStatus('企業情報の保存に失敗しました。時間をおいて再度お試しください。'),
  },
}

/** 保存は一覧用の15秒では足りないことがあるため長めに待つ */
export const COMPANY_SAVE_TIMEOUT_MS = 60_000

/** 読み直しの失敗（前に読み込めた内容を表示中）なら、表示が古いかもしれないことを添える */
export function loadErrorText(loadError: string, loaded: boolean): string {
  if (!loadError || !loaded) return loadError
  return `${loadError} 表示中の内容は最新でない可能性があります。`
}
