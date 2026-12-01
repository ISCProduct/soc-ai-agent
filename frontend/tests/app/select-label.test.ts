import { readdirSync, readFileSync, statSync } from 'fs'
import { join, relative } from 'path'

/**
 * MUI Select のアクセシブルな名前のガード（SOCAIAGENT-746）。
 *
 * `<Select>` に labelId も aria-label も無いと、スクリーンリーダーは選択中の値しか読まず、
 * 何を選ぶ欄かが伝わらない。`<InputLabel>` を並べただけでは結びつかない。
 *
 * - 開始タグに labelId か aria-label（inputProps 経由を含む）があること
 * - labelId に固定の文字列を書いたときは、同じファイルにその id を持つ要素があること
 */
const FRONTEND_ROOT = join(__dirname, '..', '..')
const SCAN_DIRS = ['app', 'components']

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name)
    return statSync(path).isDirectory() ? walk(path) : path.endsWith('.tsx') ? [path] : []
  })
}

/** `<Select` の開始タグを、波かっこの深さ 0 の `>` まで取り出す。 */
function extractSelectOpenTags(src: string): string[] {
  const tags: string[] = []
  const re = /<Select(?=[\s>/])/g
  let m: RegExpExecArray | null
  while ((m = re.exec(src)) !== null) {
    let depth = 0
    let i = m.index + m[0].length
    for (; i < src.length; i++) {
      const c = src[i]
      if (c === '{') depth++
      else if (c === '}') depth--
      else if (c === '>' && depth === 0 && src[i - 1] !== '=') break
    }
    tags.push(src.slice(m.index, i + 1))
  }
  return tags
}

const files = SCAN_DIRS.flatMap((d) => walk(join(FRONTEND_ROOT, d)))

describe('MUI Select のラベル', () => {
  it('すべての Select に labelId か aria-label がある', () => {
    const missing = files.flatMap((file) =>
      extractSelectOpenTags(readFileSync(file, 'utf8'))
        .filter((tag) => !/\blabelId=|['"]?aria-label(ledby)?['"]?\s*[:=]/.test(tag))
        .map((tag) => `${relative(FRONTEND_ROOT, file)}: ${tag.split('\n')[0]}`),
    )
    expect(missing).toEqual([])
  })

  it('固定の labelId は同じファイルの要素の id を指す', () => {
    const dangling = files.flatMap((file) => {
      const src = readFileSync(file, 'utf8')
      return extractSelectOpenTags(src)
        .map((tag) => tag.match(/\blabelId="([^"]+)"/)?.[1])
        .filter((id): id is string => !!id && !src.includes(`id="${id}"`))
        .map((id) => `${relative(FRONTEND_ROOT, file)}: ${id}`)
    })
    expect(dangling).toEqual([])
  })
})
