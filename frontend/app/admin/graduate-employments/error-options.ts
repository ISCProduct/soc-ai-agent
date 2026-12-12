import type { AdminErrorMessageOptions } from '@/lib/admin/fetch'

/**
 * 就職実績の登録・編集で出すエラー文言（SOCAIAGENT-927）。
 * 403 は読み込み・保存とも権限不足と分かる文言に揃える（サーバーの文言は英語のことがあるため）。
 */
export const GRADUATE_EMPLOYMENT_ERROR_OPTIONS: AdminErrorMessageOptions = {
  byStatus: { 403: 'この操作を行う権限がありません。担当の管理者に確認してください。' },
}

/** 保存は一覧用の15秒では足りないことがあるため長めに待つ（打ち切ってもサーバー側で登録済みのことがある） */
export const GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS = 60_000
