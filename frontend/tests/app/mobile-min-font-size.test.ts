import fs from 'fs'
import path from 'path'

/**
 * 学生がスマホで使う画面に、12px 未満の文字の指定を残さない（SOCAIAGENT-1020、UI ルール 20・21章）。
 * 予定・オンボーディング・プロフィールの4ファイルで、sx などの fontSize の値を読んで確かめる。
 * 数値は px、rem は 16px として換算する。'inherit' などの換算できない値は対象外。
 * 大きさはテーマの variant（caption は 14px）か、MUI の既定（Chip small は 13px）に任せる。
 */
const FILES = [
  'app/schedule/components/ScheduleCalendar.tsx',
  'app/schedule/components/ScheduleEventList.tsx',
  'app/onboarding/page-content.tsx',
  'app/profile/components/ProfileSummaryCard.tsx',
]

const MIN_PX = 12

/** `fontSize: …` の値（ブレークポイントの { xs, sm } も含む）を px で返す。換算できない値は落とす */
function fontSizesInPx(src: string): number[] {
  const out: number[] = []
  const re = /fontSize:\s*(\{[^}]*\}|'[^']*'|"[^"]*"|\d+(?:\.\d+)?)/g
  for (const m of src.matchAll(re)) {
    const raw = m[1]
    const values = raw.startsWith('{')
      ? [...raw.matchAll(/:\s*('[^']*'|"[^"]*"|\d+(?:\.\d+)?)/g)].map((v) => v[1])
      : [raw]
    for (const v of values) {
      const px = toPx(v.replace(/^['"]|['"]$/g, ''))
      if (px !== null) out.push(px)
    }
  }
  return out
}

function toPx(value: string): number | null {
  const n = /^(\d+(?:\.\d+)?)(px|rem)?$/.exec(value.trim())
  if (!n) return null
  const num = Number(n[1])
  return n[2] === 'rem' ? num * 16 : num
}

describe('fontSizesInPx（検査の読み取り）', () => {
  it('数値・px・rem・ブレークポイントの指定を px で読む', () => {
    expect(fontSizesInPx("sx={{ fontSize: 11, height: 20 }}")).toEqual([11])
    expect(fontSizesInPx("sx={{ fontSize: '0.7rem' }}")).toEqual([11.2])
    expect(fontSizesInPx("sx={{ fontSize: { xs: '0.55rem', sm: '14px' } }}")).toEqual([8.8, 14])
  })

  it('換算できない値と、アイコンの fontSize="small" は読まない', () => {
    expect(fontSizesInPx("sx={{ fontSize: 'inherit' }} <Icon fontSize=\"small\" />")).toEqual([])
  })
})

describe('学生のスマホ画面の文字の大きさ（SOCAIAGENT-1020）', () => {
  it.each(FILES)('%s に 12px 未満の fontSize が無い', (file) => {
    const src = fs.readFileSync(path.join(process.cwd(), file), 'utf-8')
    const tooSmall = fontSizesInPx(src).filter((px) => px < MIN_PX)
    expect(tooSmall).toEqual([])
  })
})
