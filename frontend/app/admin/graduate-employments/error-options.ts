import type { AdminErrorMessageOptions } from '@/lib/admin/fetch'

const SERVER_ERROR_MESSAGE = 'サーバーでエラーが発生しました。時間をおいて再度お試しください。'

/**
 * 就職実績の登録・編集で出すエラー文言（SOCAIAGENT-927）。
 * サーバーの文言が英語（例: 400 の `school_id is required`）のとき、日本語の理由に差し替える。
 * サーバーが日本語の理由を返したときはそちらが出る（toAdminErrorMessage）。
 */
export const GRADUATE_EMPLOYMENT_ERROR_OPTIONS: AdminErrorMessageOptions = {
  byStatus: {
    400: '入力内容に不足があるため保存できませんでした。企業・担当校などの入力内容を確認してください。',
    403: 'この操作を行う権限がありません。担当の管理者に確認してください。',
    // 削除済み・存在しない ID は英語の `not found` が返る
    404: '就職情報が見つかりませんでした。削除された可能性があります。一覧から開き直してください。',
    // 500 の本文は英語（例: failed to fetch company names）、502/503/504 はゲートウェイの文言のため日本語に揃える
    500: SERVER_ERROR_MESSAGE,
    502: SERVER_ERROR_MESSAGE,
    503: SERVER_ERROR_MESSAGE,
    504: SERVER_ERROR_MESSAGE,
  },
}

/** 担当校の制限がある職員で担当校が0件のとき（school_id を決められず登録できない） */
export const NO_ASSIGNED_SCHOOL_MESSAGE = '担当校が設定されていないため登録できません。管理者に担当校の設定を依頼してください。'

/** 保存は一覧用の15秒では足りないことがあるため長めに待つ（打ち切ってもサーバー側で登録済みのことがある） */
export const GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS = 60_000
