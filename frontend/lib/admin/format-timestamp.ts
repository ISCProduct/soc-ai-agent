import { formatDateTime } from '@/lib/i18n/format'

// Backend が `2006-01-02 15:04:05` で返す日時（タイムゾーン表記なし）。
const NAIVE_DATETIME = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/

/**
 * 管理画面の API が返す日時文字列を、画面に出す文字列にする。
 *
 * - RFC3339（`2026-11-30T05:12:33.123456Z`、`+09:00` 付きも）: そのまま日時として読む。
 * - `YYYY-MM-DD HH:mm:ss`（例: /api/admin/users の updated_at）: タイムゾーン表記が無い。
 *   Backend は DB 接続が loc=Local で、ECS コンテナは UTC のため、UTC の時刻とみなして読む。
 *   `new Date()` に直接渡すと閲覧者のローカル時刻として解釈され、9 時間ずれる。
 * - 空・空白だけ・null・undefined: fallback（既定 `-`）。
 * - 解釈できない文字列: 元の文字列（`Invalid Date` と出さない）。
 * 表示は閲覧者のタイムゾーン（他の管理画面の formatDateTime と同じ）。
 */
export function formatAdminTimestamp(value: string | null | undefined, fallback = '-'): string {
  if (!value?.trim()) return fallback
  const date = new Date(NAIVE_DATETIME.test(value) ? `${value.replace(' ', 'T')}Z` : value)
  return Number.isNaN(date.getTime()) ? value : formatDateTime(date)
}
