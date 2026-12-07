/**
 * @jest-environment jsdom
 */
import type { CompanyCandidate } from '@/app/resume/types'
import {
  buildFindings,
  overlayRect,
  parseBBox,
  countBySeverity,
  getSeverityConfig,
  pageCountOf,
  isAnnotatedPdfResponse,
  mapDbCompanyResults,
  mapWebSearchResults,
  parseApiErrorMessage,
  parseItemScores,
  RUBRIC_CRITERIA,
  RUBRIC_SCORE_MAX,
  severityConfig,
  nextDisplayPercent,
} from '@/app/resume/utils'

describe('severityConfig / getSeverityConfig', () => {
  it('既知の severity に設定を返す', () => {
    // 字形（Icon）も持つ（#2218）。色・文字・枠の色はこれまでどおり
    expect(severityConfig.critical).toMatchObject({
      color: 'error',
      label: '重大',
      borderColor: '#d32f2f',
    })
    expect(severityConfig.critical.Icon).toBeDefined()
    expect(severityConfig.warning.label).toBe('注意')
    expect(severityConfig.info.color).toBe('info')
  })

  it('未知の severity にはデフォルト表示を返す', () => {
    expect(getSeverityConfig('unknown')).toMatchObject({
      color: 'default',
      label: 'unknown',
      borderColor: '#9e9e9e',
    })
    expect(getSeverityConfig('unknown').Icon).toBeDefined()
  })

  it('既知の severity は getSeverityConfig でも同じ値', () => {
    expect(getSeverityConfig('critical')).toEqual(severityConfig.critical)
  })
})

describe('parseApiErrorMessage', () => {
  it('JSON の error フィールドを優先する', () => {
    expect(parseApiErrorMessage('{"error":"詳細エラー"}', 'デフォルト')).toBe('詳細エラー')
  })

  it('JSON の message フィールドをフォールバックする', () => {
    expect(parseApiErrorMessage('{"message":"メッセージ"}', 'デフォルト')).toBe('メッセージ')
  })

  it('JSON でない場合は生テキストを返す', () => {
    expect(parseApiErrorMessage('plain error', 'デフォルト')).toBe('plain error')
  })

  it('空文字の場合はデフォルトを返す', () => {
    expect(parseApiErrorMessage('', 'デフォルト')).toBe('デフォルト')
  })
})

describe('mapDbCompanyResults', () => {
  it('companies 配列を候補に変換する', () => {
    const list = mapDbCompanyResults({
      companies: [
        { id: 1, name: '株式会社A', description: '説明A' },
        { id: 2, name: '株式会社B' },
      ],
    })

    expect(list).toEqual<CompanyCandidate[]>([
      {
        name: '株式会社A',
        description: '説明A',
        source: 'db',
        exists: true,
        confidence: 'high',
        company_id: 1,
      },
      {
        name: '株式会社B',
        description: '',
        source: 'db',
        exists: true,
        confidence: 'high',
        company_id: 2,
      },
    ])
  })

  it('name がないエントリは除外する', () => {
    expect(mapDbCompanyResults({ companies: [{ id: 1 }, { name: '有効' }] })).toHaveLength(1)
  })

  it('配列を直接渡しても変換できる', () => {
    expect(mapDbCompanyResults([{ name: '直接' }])).toEqual([
      expect.objectContaining({ name: '直接', source: 'db' }),
    ])
  })
})

describe('mapWebSearchResults', () => {
  it('results を候補に変換する', () => {
    const list = mapWebSearchResults({
      results: [
        {
          name: 'WEB企業',
          description: 'WEB説明',
          source: 'web',
          confidence: 'medium',
          company_id: 10,
          evidence_urls: ['https://example.com'],
        },
      ],
    })

    expect(list).toEqual([
      {
        name: 'WEB企業',
        description: 'WEB説明',
        source: 'web',
        exists: true,
        confidence: 'medium',
        company_id: 10,
        evidence_urls: ['https://example.com'],
      },
    ])
  })

  it('exists: false の候補は除外する', () => {
    expect(mapWebSearchResults({
      results: [{ name: '除外', exists: false }, { name: '残る' }],
    })).toHaveLength(1)
  })

  it('source 省略時は web_search を使う', () => {
    expect(mapWebSearchResults({ results: [{ name: 'A' }] })[0].source).toBe('web_search')
  })
  it('null / 非オブジェクトは空配列', () => {
    expect(mapDbCompanyResults(null)).toEqual([])
    expect(mapDbCompanyResults('x')).toEqual([])
    expect(mapWebSearchResults(null)).toEqual([])
    expect(mapWebSearchResults(undefined)).toEqual([])
  })
})

describe('isAnnotatedPdfResponse', () => {
  it('application/pdf の Content-Type を PDF と判定する', () => {
    expect(isAnnotatedPdfResponse('application/pdf', '', 200)).toBe(true)
  })

  it('Content-Disposition に .pdf があれば PDF と判定する', () => {
    expect(isAnnotatedPdfResponse('application/octet-stream', 'attachment; filename="a.pdf"', 200)).toBe(true)
  })

  it('206 または content-length/range 付き 200 を PDF ありと判定する', () => {
    expect(isAnnotatedPdfResponse('application/octet-stream', '', 206)).toBe(true)
    expect(isAnnotatedPdfResponse('application/octet-stream', '', 200, '1', null)).toBe(true)
    expect(isAnnotatedPdfResponse('application/octet-stream', '', 200, null, 'bytes 0-0/10')).toBe(true)
    expect(isAnnotatedPdfResponse('application/octet-stream', '', 200)).toBe(false)
  })

  it('PDF でない応答は false', () => {
    expect(isAnnotatedPdfResponse('application/json', '', 404)).toBe(false)
  })
})

describe('parseItemScores', () => {
  const fullScores = JSON.stringify({
    specificity: 4,
    achievement: 3,
    role_fit: 5,
    completeness: 2,
    readability: 1,
  })

  it('ルーブリックの定義順で内訳を返す', () => {
    expect(parseItemScores(fullScores)).toEqual([
      { key: 'specificity', label: '具体性', score: 4 },
      { key: 'achievement', label: '成果の明示', score: 3 },
      { key: 'role_fit', label: '職種適合', score: 5 },
      { key: 'completeness', label: '記載の網羅性', score: 2 },
      { key: 'readability', label: '読みやすさ', score: 1 },
    ])
  })

  it('内訳が無いレビュー（#1529 以前の行・スコア無し）は空配列', () => {
    expect(parseItemScores(undefined)).toEqual([])
    expect(parseItemScores(null)).toEqual([])
    expect(parseItemScores('')).toEqual([])
  })

  it('壊れたJSON・オブジェクト以外は空配列', () => {
    expect(parseItemScores('{"specificity":')).toEqual([])
    expect(parseItemScores('[1,2,3]')).toEqual([])
    expect(parseItemScores('"text"')).toEqual([])
  })

  it('値域外・数値以外・未知のキーは落とす（誤った内訳を出さない）', () => {
    const scores = JSON.stringify({
      specificity: 80, // 100点満点で返された
      achievement: '3', // 文字列
      role_fit: -1, // 負値
      completeness: 2, // 正常
      passion: 5, // 未知のキー
    })
    expect(parseItemScores(scores)).toEqual([
      { key: 'completeness', label: '記載の網羅性', score: 2 },
    ])
  })

  it('評価項目とその満点はバックエンドの定義と揃えている', () => {
    expect(RUBRIC_CRITERIA.map((c) => c.key)).toEqual([
      'specificity',
      'achievement',
      'role_fit',
      'completeness',
      'readability',
    ])
    expect(RUBRIC_SCORE_MAX).toBe(5)
  })
})

describe('buildFindings', () => {
  const item = (id: number, page: number, severity: string, message = `指摘${id}`) => ({ id, page_number: page, severity, message })

  it('ページ順に並べ、同じページではAI→ルールの順で通し番号を振る', () => {
    const findings = buildFindings({
      items: [item(1, 2, 'warning'), item(2, 1, 'critical')],
      format_findings: [{ rule: 'r', severity: 'warning', start: 0, end: 1, message: 'ルール', fix: '直す', page_hint: 1 }],
    })
    expect(findings.map((f) => [f.no, f.page, f.source])).toEqual([
      [1, 1, 'ai'],
      [2, 1, 'rule'],
      [3, 2, 'ai'],
    ])
  })

  it('読み取りが不確かな行は書き換え案を空にし、書き換え案と同じ補足は繰り返さない', () => {
    const [a, b] = buildFindings({
      items: [
        { ...item(1, 1, 'info'), rewrite: '直した文', rewrite_withheld: 'low_ocr_confidence', suggestion: '補足' },
        { ...item(2, 1, 'info'), rewrite: '直した文', suggestion: '直した文' },
      ],
    })
    expect(a.withheld).toBe(true)
    expect(a.rewrite).toBe('')
    expect(a.supplement).toBe('補足')
    expect(b.supplement).toBe('')
  })

  it('知らない重要度は注意として扱い、ページ番号が無ければ1ページ目にする', () => {
    const [f] = buildFindings({ items: [item(1, 0, 'mystery')] })
    expect(f.severity).toBe('warning')
    expect(f.page).toBe(1)
  })

  it('重要度ごとの件数とページ数を数える', () => {
    const findings = buildFindings({ items: [item(1, 1, 'critical'), item(2, 3, 'info'), item(3, 3, 'info')] })
    expect(countBySeverity(findings)).toEqual({ critical: 1, warning: 0, info: 2 })
    expect(pageCountOf(findings)).toBe(3)
    expect(pageCountOf([])).toBe(1)
  })
})

describe('parseBBox / overlayRect（書類の上の位置）', () => {
  const raw = JSON.stringify({ bbox: [124, 434, 625, 463], page_width: 1240, page_height: 1755 })

  it('Backend が保存する形式を読む', () => {
    expect(parseBBox(raw)).toEqual({ x0: 124, y0: 434, x1: 625, y1: 463, pageWidth: 1240, pageHeight: 1755 })
  })

  it('ページの大きさが無い・壊れている・向きが逆なら null（間違った場所を指さない）', () => {
    expect(parseBBox(undefined)).toBeNull()
    expect(parseBBox('')).toBeNull()
    expect(parseBBox('not json')).toBeNull()
    expect(parseBBox(JSON.stringify([1, 2, 3, 4]))).toBeNull() // ページの大きさが無い古い形式
    expect(parseBBox(JSON.stringify({ bbox: [1, 2, 3], page_width: 10, page_height: 10 }))).toBeNull()
    expect(parseBBox(JSON.stringify({ bbox: [5, 5, 1, 9], page_width: 10, page_height: 10 }))).toBeNull()
    expect(parseBBox(JSON.stringify({ bbox: [1, 1, 5, 9], page_width: 0, page_height: 10 }))).toBeNull()
    expect(parseBBox(JSON.stringify({ bbox: ['a', 1, 5, 9], page_width: 10, page_height: 10 }))).toBeNull()
  })

  it('ページに対する割合にする。描く大きさによらず同じ場所を指す', () => {
    const r = overlayRect({ x0: 100, y0: 200, x1: 300, y1: 260, pageWidth: 1000, pageHeight: 2000 })
    expect(r.left).toBeCloseTo(10)
    expect(r.top).toBeCloseTo(10)
    expect(r.width).toBeCloseTo(20)
    expect(r.height).toBeCloseTo(3)
  })

  it('ページの外にはみ出す分は切る', () => {
    const r = overlayRect({ x0: -50, y0: 10, x1: 1200, y1: 20, pageWidth: 1000, pageHeight: 100 })
    expect(r.left).toBe(0)
    expect(r.width).toBe(100)
  })

  it('buildFindings は AI の指摘に位置を付け、ルールの指摘には付けない', () => {
    const [ai, rule] = buildFindings({
      items: [{ id: 1, page_number: 1, severity: 'warning', message: 'm', bbox: raw }],
      format_findings: [{ rule: 'r', severity: 'warning', start: 0, end: 1, message: 'ルール', fix: '', page_hint: 1 }],
    })
    expect(ai.box).not.toBeNull()
    expect(rule.box).toBeNull()
  })
})

// 進み具合の％は Backend が節目で送る固定値（5/30/50/85）。そのままだと一気に跳んで長く止まるので、
// 表示は時間に応じて少しずつ進める（SOCAIAGENT-844）
describe('nextDisplayPercent', () => {
  it('進捗を受け取る前は動かさない', () => {
    expect(nextDisplayPercent(0, null, 1)).toBe(0)
  })

  it('段階の上限（次の段階の手前）に向けて少しずつ進み、上限は超えない', () => {
    const once = nextDisplayPercent(50, { stage: 2, percent: 50 }, 1)
    expect(once).toBeGreaterThan(50)
    expect(once).toBeLessThan(55)
    let v = 50
    for (let i = 0; i < 1000; i++) v = nextDisplayPercent(v, { stage: 2, percent: 50 }, 1)
    expect(v).toBeLessThanOrEqual(84)
    expect(v).toBeGreaterThan(80)
  })

  it('最終段階は 99 で止まり、100 にはしない', () => {
    let v = 85
    for (let i = 0; i < 1000; i++) v = nextDisplayPercent(v, { stage: 3, percent: 85 }, 1)
    expect(v).toBeLessThanOrEqual(99)
    expect(v).toBeGreaterThan(95)
  })

  it('次の段階を受け取ったら、一気に跳ばずに追いつく', () => {
    const steps: number[] = []
    let v = 6
    for (let i = 0; i < 10; i++) {
      const next = nextDisplayPercent(v, { stage: 1, percent: 30 }, 0.5)
      steps.push(next - v)
      v = next
    }
    expect(v).toBeGreaterThanOrEqual(30)
    expect(Math.max(...steps)).toBeLessThanOrEqual(15)
  })

  it('逆戻りしない', () => {
    expect(nextDisplayPercent(40, { stage: 1, percent: 30 }, 1)).toBeGreaterThanOrEqual(40)
  })

  it('表示が段階の上限より上にあっても下げない', () => {
    expect(nextDisplayPercent(40, { stage: 0, percent: 5 }, 1)).toBe(40)
  })

  it('負の段階番号は最初の段階として扱う', () => {
    const v = nextDisplayPercent(10, { stage: -1, percent: 5 }, 1)
    expect(Number.isFinite(v)).toBe(true)
    expect(v).toBeLessThanOrEqual(29)
  })

  it('範囲外の段階番号でも上限 99 を超えない', () => {
    expect(nextDisplayPercent(99, { stage: 9, percent: 85 }, 100)).toBeLessThanOrEqual(99)
  })
})
