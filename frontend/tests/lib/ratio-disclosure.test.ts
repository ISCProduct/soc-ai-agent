import { readdirSync, readFileSync, existsSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { ratioDisclosure, safeSourceURL, sourceName } from '@/lib/company/ratio-disclosure'

test('source links cannot execute scripts', () => {
  expect(safeSourceURL('javascript:alert(1)')).toBeNull()
  expect(safeSourceURL('https://example.com/company')).toBe('https://example.com/company')
})

describe('ratioDisclosure: 出典のある保有割合だけを表示する', () => {
  const sourced = { ratio: 100, source_type: 'edinet', source_title: '架空HD 有価証券報告書', source_url: 'https://example.com/yuho', source_excerpt: '議決権の所有割合 100%', source_as_of: '2026-06-30', verification_status: 'verified' }
  test.each([
    ['有価証券報告書・確認済み', sourced, {}, '保有割合 100%（2026年6月30日時点・有価証券報告書）', '100%'],
    ['持つ側の社名を入れる', sourced, { holder: '架空HD' }, '架空HDの保有割合 100%（2026年6月30日時点・有価証券報告書）', '100%'],
    ['詳細では資料名を優先', sourced, { preferTitle: true }, '保有割合 100%（2026年6月30日時点・架空HD 有価証券報告書）', '100%'],
    ['資料名が無ければ種別名', { ...sourced, source_title: ' ' }, { preferTitle: true }, '保有割合 100%（2026年6月30日時点・有価証券報告書）', '100%'],
    ['抜粋だけでも出典あり', { ...sourced, source_url: '' }, {}, '保有割合 100%（2026年6月30日時点・有価証券報告書）', '100%'],
    ['未確認は文字で添える', { ...sourced, verification_status: 'unverified' }, {}, '保有割合 100%（2026年6月30日時点・有価証券報告書・未確認）', '100%（未確認）'],
    ['状態が無い値も未確認', { ...sourced, verification_status: undefined }, {}, '保有割合 100%（2026年6月30日時点・有価証券報告書・未確認）', '100%（未確認）'],
    ['日時形式の基準日（日付部分をそのまま読む）', { ...sourced, source_as_of: '2026-03-31T00:00:00+09:00' }, {}, '保有割合 100%（2026年3月31日時点・有価証券報告書）', '100%'],
    ['基準日なし', { ...sourced, source_as_of: '' }, {}, '保有割合 100%（基準日未確認・有価証券報告書）', '100%'],
    ['存在しない月', { ...sourced, source_as_of: '2026-13-01' }, {}, '保有割合 100%（基準日未確認・有価証券報告書）', '100%'],
    ['存在しない日', { ...sourced, source_as_of: '2026-02-30' }, {}, '保有割合 100%（基準日未確認・有価証券報告書）', '100%'],
    ['年月だけ', { ...sourced, source_as_of: '2026-06' }, {}, '保有割合 100%（基準日未確認・有価証券報告書）', '100%'],
    ['大文字の種別', { ...sourced, source_type: ' Press_Release ' }, {}, '保有割合 100%（2026年6月30日時点・プレスリリース）', '100%'],
  ])('%s', (_, edge, options, text, short) => {
    expect(ratioDisclosure(edge, options)).toMatchObject({ text, short })
  })
  test.each([
    ['資料名があれば資料名でリンク', sourced, { label: '架空HD 有価証券報告書', url: 'https://example.com/yuho' }],
    ['資料名が無ければ種別名でリンク', { ...sourced, source_title: '' }, { label: '有価証券報告書', url: 'https://example.com/yuho' }],
    ['URL が無ければリンクは作らない（抜粋で表示はする）', { ...sourced, source_url: '' }, null],
    ['スクリプトURLではリンクを作らない（抜粋で表示はする）', { ...sourced, source_url: 'javascript:alert(1)' }, null],
    ['未確認の行は資料名の前に種別名を付ける', { ...sourced, source_type: 'company_ir', source_title: '有価証券報告書（金融庁 EDINET）', verification_status: 'unverified' }, { label: '企業のIR『有価証券報告書（金融庁 EDINET）』', url: 'https://example.com/yuho' }],
    ['未確認で資料名が無ければ種別名だけ', { ...sourced, source_type: 'company_ir', source_title: '', verification_status: 'unverified' }, { label: '企業のIR', url: 'https://example.com/yuho' }],
  ])('出典リンク: %s', (_, edge, source) => {
    const disclosure = ratioDisclosure(edge)
    expect(disclosure).not.toBeNull()
    expect(disclosure?.source).toEqual(source)
  })
  test.each([
    [0.04, '0.1%未満'], [0.1, '0.1%'], [57.3, '57.3%'], [33.333, '33.3%'], [99.96, '99.9%'], [99.99999999, '99.9%'], [99.9999999999, '99.9%'], [100, '100%'],
  ])('比率 %p は小数1位で切り捨てて %s', (ratio, short) => {
    expect(ratioDisclosure({ ...sourced, ratio })?.short).toBe(short)
  })
  test.each([
    ['official_document', '公式資料'], ['official_company', '企業の公式資料'],
    ['edinet', '有価証券報告書'], ['securities_report', '有価証券報告書'],
    ['ir', '企業のIR'], ['company_ir', '企業のIR'], ['official', '企業の公式発表'],
    ['press_release', 'プレスリリース'], ['tdnet', '適時開示'],
    ['public_registry', '公的登録情報'], ['manual', '手動確認'],
  ])('出典種別 %s は「%s」と呼ぶ', (sourceType, label) => {
    expect(ratioDisclosure({ ...sourced, source_type: sourceType })?.text).toBe(`保有割合 100%（2026年6月30日時点・${label}）`)
  })
  test.each([
    ['比率なし', { ...sourced, ratio: undefined }],
    ['比率null', { ...sourced, ratio: null }],
    ['比率0', { ...sourced, ratio: 0 }],
    ['比率が負', { ...sourced, ratio: -1 }],
    ['比率が100を超える', { ...sourced, ratio: 100.0001 }],
    ['比率NaN', { ...sourced, ratio: Number.NaN }],
    ['URLも抜粋も無い', { ...sourced, source_url: '', source_excerpt: '  ' }],
    ['スクリプトURLだけ', { ...sourced, source_url: 'javascript:alert(1)', source_excerpt: '' }],
    ['移行前のデータ', { ...sourced, source_type: 'legacy' }],
    ['Web検索の推定', { ...sourced, source_type: 'web_search' }],
    ['AI抽出の推定', { ...sourced, source_type: 'llm_extract' }],
    ['推定を含む複合', { ...sourced, source_type: 'gbizinfo+web_search' }],
    ['出典種別なし', { ...sourced, source_type: undefined }],
    ['未知の出典種別', { ...sourced, source_type: 'blog' }],
    ['constructor', { ...sourced, source_type: 'constructor' }],
    ['__proto__', { ...sourced, source_type: '__proto__' }],
    ['toString', { ...sourced, source_type: 'toString' }],
    ['出典項目の無い図（管理画面の形）', { ratio: 100 }],
  ])('%s は表示しない', (_, edge) => {
    expect(ratioDisclosure(edge)).toBeNull()
  })
})

// 小さな CSV 読み取り（二重引用符・引用内のカンマと改行に対応）。テスト専用。
function parseCSV(text: string): Record<string, string>[] {
  const rows: string[][] = [[]]
  let field = '', quoted = false
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') { field += '"'; i++ } else if (ch === '"') quoted = false; else field += ch
    } else if (ch === '"') quoted = true
    else if (ch === ',') { rows[rows.length - 1].push(field); field = '' } else if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && text[i + 1] === '\n') i++
      rows[rows.length - 1].push(field); field = ''; rows.push([])
    } else field += ch
  }
  rows[rows.length - 1].push(field)
  const [header, ...body] = rows.filter((row) => row.some((value) => value !== ''))
  return body.map((row) => Object.fromEntries(header.map((key, index) => [key, row[index] ?? ''])))
}

test('取り込み用データの比率つき行は、すべて表示できる（許可リストの漏れを防ぐ）', () => {
  const releases = resolve(__dirname, '../../../automation/company_dataset/releases')
  const rows = readdirSync(releases).map((dir) => join(releases, dir, 'relations.csv')).filter(existsSync)
    .flatMap((file) => parseCSV(readFileSync(file, 'utf8')).map((row) => ({ file, row })))
    .filter(({ row }) => row.ratio?.trim())
  expect(rows.length).toBeGreaterThan(0)
  const hidden = rows.filter(({ row }) => !ratioDisclosure({
    ratio: Number(row.ratio), source_type: row.source_type, source_url: row.source_url, source_excerpt: row.source_excerpt,
    source_as_of: row.as_of, verification_status: row.verification_status,
  })).map(({ file, row }) => `${file}: ${row.source_type} ${row.ratio}`)
  expect(hidden).toEqual([])
})

describe('sourceName: 出典の呼び方（未確認の行は資料名だけで名乗らせない）', () => {
  const base = { source_type: 'company_ir', source_title: '有価証券報告書（金融庁 EDINET）', source_url: 'https://example.com/ir' }
  test.each([
    ['確認済みは資料名', { ...base, verification_status: 'verified' }, '有価証券報告書（金融庁 EDINET）'],
    ['確認済みで資料名なしは種別名', { ...base, source_title: '', verification_status: 'verified' }, '企業のIR'],
    ['確認済みで種別も資料名も無ければ URL', { ...base, source_type: 'gbizinfo', source_title: '', verification_status: 'verified' }, 'https://example.com/ir'],
    ['未確認は種別名『資料名』', { ...base, verification_status: 'unverified' }, '企業のIR『有価証券報告書（金融庁 EDINET）』'],
    ['状態なしも未確認扱い', base, '企業のIR『有価証券報告書（金融庁 EDINET）』'],
    ['未確認で資料名なしは種別名', { ...base, source_title: ' ', verification_status: 'unverified' }, '企業のIR'],
    ['未確認で種別が未知', { ...base, source_type: 'blog', verification_status: 'unverified' }, '種別不明の資料『有価証券報告書（金融庁 EDINET）』'],
    ['未確認で種別が constructor', { ...base, source_type: 'constructor', verification_status: 'unverified' }, '種別不明の資料『有価証券報告書（金融庁 EDINET）』'],
  ])('%s', (_, edge, name) => {
    expect(sourceName(edge)).toBe(name)
  })
  test('詳細の文言でも、未確認の行は種別名を先に付ける', () => {
    expect(ratioDisclosure({ ...base, ratio: 51, source_as_of: '2026-06-30', verification_status: 'unverified' }, { preferTitle: true })?.text)
      .toBe('保有割合 51%（2026年6月30日時点・企業のIR『有価証券報告書（金融庁 EDINET）』・未確認）')
  })
})
