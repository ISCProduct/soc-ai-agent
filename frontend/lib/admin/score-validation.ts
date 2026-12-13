export function correlationLabel(r: number): string {
  const abs = Math.abs(r)
  if (abs >= 0.7) return '強い相関'
  if (abs >= 0.4) return '中程度の相関'
  if (abs >= 0.2) return '弱い相関'
  return 'ほぼ無相関'
}

export function correlationColor(r: number): string {
  const abs = Math.abs(r)
  if (abs >= 0.7) return '#1976d2'
  if (abs >= 0.4) return '#388e3c'
  if (abs >= 0.2) return '#f57c00'
  return '#9e9e9e'
}

export function formatPercent(v: number): string {
  return `${(v * 100).toFixed(1)}%`
}

// バックエンドが 0-100 のパーセント値として返すフィールド（pass_rate, avg_completion 等）用。
// formatPercent は 0-1 の比率（traffic_ratio 等）専用なので使い分けること。
export function formatRate(v: number): string {
  return `${v.toFixed(1)}%`
}

/**
 * バリアントのトラフィック比率の入力文字列を数値にする。
 * BE は 0 以下・1 超を黙って 0.5 にするため、送信前にここで止める。
 * 空・数値でない・0 以下・1 超は null（呼び出し側が入力欄にエラーを出す）。
 */
export function parseTrafficRatio(input: string): number | null {
  if (input.trim() === '') return null
  const n = Number(input)
  if (!Number.isFinite(n) || n <= 0 || n > 1) return null
  return n
}
