// 資本関係の比率（保有割合）を画面に出してよいかの判定と文言。zod を読み込まないので管理画面からも軽く使える。

export function safeSourceURL(value?: string): string | null {
  try { const url = new URL(value ?? ''); return ['http:', 'https:'].includes(url.protocol) ? url.href : null } catch { return null }
}

// 比率の根拠として認める出典種別と、画面での呼び方。推定（web_search・llm_extract・legacy など）や
// 未知の種別はここに無いので表示しない（fail-closed）。新しい公開資料の種別を取り込むときはここに足す。
// Map にしているのは、constructor・__proto__ などの種別名がオブジェクトの既定プロパティで通り抜けないようにするため。
const RATIO_SOURCE_LABELS = new Map<string, string>([
  ['official_document', '公式資料'], ['official_company', '企業の公式資料'],
  ['edinet', '有価証券報告書'], ['securities_report', '有価証券報告書'],
  ['ir', '企業のIR'], ['company_ir', '企業のIR'], ['official', '企業の公式発表'],
  ['press_release', 'プレスリリース'], ['tdnet', '適時開示'],
  ['public_registry', '公的登録情報'], ['manual', '手動確認'],
])

/** 基準日（YYYY-MM-DD で始まる文字列）を「2026年6月30日時点」にする。実在しない日付は null。 */
export function formatAsOf(value?: string): string | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(value ?? '')
  if (!match) return null
  const [year, month, day] = match.slice(1).map(Number)
  const date = new Date(Date.UTC(year, month - 1, day))
  if (date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return null
  return `${year}年${month}月${day}日時点`
}

// 小数1位で切り捨てる（99.96 を 100% と見せない）。1e-9 は 57.3 などが浮動小数の誤差で 57.2 になるのを防ぐため。
// その 1e-9 で 100 にごく近い値が 100 に繰り上がらないよう、100 未満は 99.9 で止める。
function formatPercent(ratio: number): string {
  const floored = Math.min(Math.floor(ratio * 10 + 1e-9) / 10, ratio < 100 ? 99.9 : 100)
  return floored === 0 ? '0.1%未満' : `${floored}%`
}

export type RatioEvidence = {
  ratio?: number | null; source_type?: string; source_url?: string; source_title?: string; source_excerpt?: string
  source_as_of?: string; verification_status?: string
}

/**
 * 出典の呼び方（リンクの文字・詳細の文言）。資料名（source_title）は取り込み元の文字列そのままなので、
 * 確認済みでない行は「企業のIR『…』」のように出典種別名を先に付け、資料名だけで別の資料を名乗れないようにする。
 */
export function sourceName(edge: RatioEvidence): string {
  const kind = RATIO_SOURCE_LABELS.get(edge.source_type?.trim().toLowerCase() ?? '')
  const title = edge.source_title?.trim()
  if (edge.verification_status === 'verified') return title || kind || edge.source_url || ''
  return title ? `${kind ?? '種別不明の資料'}『${title}』` : kind || edge.source_url || ''
}
/**
 * 保有割合の表示文言。出典（URL か抜粋）と認めた出典種別が無い比率は null（どの図にも出さない）。
 * text は詳細・カード・文章の一覧用、short は線のラベル用。確認済みでない値は「未確認」を文字で添える。
 * source は出典リンク（資料名か種別名と、安全な URL）。URL が無い・http(s) でないときは null。
 * holder は持つ側（親側）の社名。preferTitle は詳細向けで、種別名の代わりに sourceName（資料名つき）を使う。
 */
export function ratioDisclosure(edge: RatioEvidence, { holder, preferTitle = false }: { holder?: string; preferTitle?: boolean } = {}): { text: string; short: string; source: { label: string; url: string } | null } | null {
  const { ratio } = edge
  if (typeof ratio !== 'number' || !(ratio > 0 && ratio <= 100)) return null
  const label = RATIO_SOURCE_LABELS.get(edge.source_type?.trim().toLowerCase() ?? '')
  const url = safeSourceURL(edge.source_url)
  if (!label || (!url && !edge.source_excerpt?.trim())) return null
  const source = preferTitle ? sourceName(edge) : label
  const percent = formatPercent(ratio)
  const unverified = edge.verification_status !== 'verified'
  return {
    text: `${holder ? `${holder}の` : ''}保有割合 ${percent}（${formatAsOf(edge.source_as_of) ?? '基準日未確認'}・${source}${unverified ? '・未確認' : ''}）`,
    short: unverified ? `${percent}（未確認）` : percent,
    source: url ? { label: sourceName(edge), url } : null,
  }
}
