/**
 * 見出し構造と入力欄の名前の静的チェック（SOCAIAGENT-1021、UI ルール 22章）。
 *
 * 1. app/ の各ルート（page.tsx）に h1 が1つはあること。
 *    page.tsx から import（動的 import を含む）を辿り、そのどこかで h1 を描いていればよい。
 *    h1 とみなすのは <h1>、component="h1"、component を付けない variant="h1" の3つ。
 * 2. 名前の無い入力欄が無いこと。
 *    TextField は label・aria-label・aria-labelledby・inputProps／slotProps の aria-label のどれか、
 *    Checkbox は aria-label・aria-labelledby・inputProps／slotProps の aria-label のどれか（FormControlLabel の control は除く）、
 *    src を渡す Avatar は alt が要る。
 *
 * JSX は TypeScript の構文解析で読む（文字列の検索では属性の位置や改行で取りこぼすため）。
 * 除外は理由つきでこのファイルに書く。
 */
import fs from 'fs'
import path from 'path'
import ts from 'typescript'

const ROOT = process.cwd()

// --- ファイルの読み込みと import の解決 -------------------------------------------------

const sourceCache = new Map<string, ts.SourceFile>()

function parse(file: string): ts.SourceFile {
  let sf = sourceCache.get(file)
  if (!sf) {
    sf = ts.createSourceFile(file, fs.readFileSync(file, 'utf-8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
    sourceCache.set(file, sf)
  }
  return sf
}

function resolveLocal(fromFile: string, spec: string): string | null {
  let base: string
  if (spec.startsWith('@/')) base = path.join(ROOT, spec.slice(2))
  else if (spec.startsWith('.')) base = path.resolve(path.dirname(fromFile), spec)
  else return null
  for (const cand of [base, `${base}.tsx`, `${base}.ts`, path.join(base, 'index.tsx'), path.join(base, 'index.ts')]) {
    if (/\.tsx?$/.test(cand) && fs.existsSync(cand) && fs.statSync(cand).isFile()) return cand
  }
  return null
}

function localImports(file: string): string[] {
  const sf = parse(file)
  const out: string[] = []
  const visit = (node: ts.Node) => {
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
      // 型だけの import は描画に関係しない
      if (!(ts.isImportDeclaration(node) && node.importClause?.isTypeOnly)) {
        const r = resolveLocal(file, node.moduleSpecifier.text)
        if (r) out.push(r)
      }
    }
    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
      const arg = node.arguments[0]
      if (arg && ts.isStringLiteral(arg)) {
        const r = resolveLocal(file, arg.text)
        if (r) out.push(r)
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(sf)
  return out
}

// --- JSX の属性 ---------------------------------------------------------------------

type JsxTag = ts.JsxOpeningElement | ts.JsxSelfClosingElement

function tagName(el: JsxTag): string {
  return el.tagName.getText()
}

function attr(el: JsxTag, name: string): ts.JsxAttribute | undefined {
  return el.attributes.properties.find(
    (p): p is ts.JsxAttribute => ts.isJsxAttribute(p) && p.name.getText() === name,
  )
}

function hasSpread(el: JsxTag): boolean {
  return el.attributes.properties.some((p) => ts.isJsxSpreadAttribute(p))
}

/** 属性の値が文字列のときの値（"h1" や {'h1'}）。式なら null */
function attrString(el: JsxTag, name: string): string | null {
  const a = attr(el, name)
  if (!a?.initializer) return null
  if (ts.isStringLiteral(a.initializer)) return a.initializer.text
  if (ts.isJsxExpression(a.initializer) && a.initializer.expression && ts.isStringLiteralLike(a.initializer.expression)) {
    return a.initializer.expression.text
  }
  return null
}

/** inputProps={{ 'aria-label': ... }} や slotProps={{ input: { 'aria-label': ... } }} のように、オブジェクトの中に aria の名前があるか */
function objectHasAriaName(el: JsxTag, name: string): boolean {
  const a = attr(el, name)
  if (!a?.initializer || !ts.isJsxExpression(a.initializer) || !a.initializer.expression) return false
  return /['"]?aria-label(ledby)?['"]?\s*:/.test(a.initializer.expression.getText())
}

function forEachJsxTag(sf: ts.SourceFile, fn: (el: JsxTag) => void) {
  const visit = (node: ts.Node) => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) fn(node)
    ts.forEachChild(node, visit)
  }
  visit(sf)
}

// --- 1. h1 ------------------------------------------------------------------------

/**
 * h1 を描いていても、ページの主見出しとして数えない部品。
 * - RouteSkeleton：読み込み中の骨組み（読み込みが終わると消える）
 * - ServiceErrorView：取得に失敗したときだけ出るエラー表示
 * ただし page.tsx が直接描くとき（/error のように、それ自体がページの中身のとき）は数える。
 */
const NOT_MAIN_HEADING = new Set([
  'components/common/RouteSkeleton.tsx',
  'components/common/ServiceErrorView.tsx',
])

function rendersH1(file: string, importedByPage = false): boolean {
  if (!importedByPage && NOT_MAIN_HEADING.has(path.relative(ROOT, file).split(path.sep).join('/'))) return false
  let found = false
  forEachJsxTag(parse(file), (el) => {
    if (found) return
    const name = tagName(el)
    if (name === 'h1') found = true
    else if (attrString(el, 'component') === 'h1') found = true
    else if (attrString(el, 'variant') === 'h1' && !attr(el, 'component')) found = true
  })
  return found
}

function routeHasH1(pageFile: string): boolean {
  const direct = new Set(localImports(pageFile))
  const seen = new Set<string>()
  const stack = [pageFile]
  while (stack.length) {
    const f = stack.pop()!
    if (seen.has(f)) continue
    seen.add(f)
    if (rendersH1(f, direct.has(f))) return true
    stack.push(...localImports(f))
  }
  return false
}

/** 画面を描かず、別のページへ送るだけのルート（redirect / permanentRedirect を呼び、JSX が無い） */
function isRedirectOnly(pageFile: string): boolean {
  const sf = parse(pageFile)
  let hasJsx = false
  let redirects = false
  const visit = (node: ts.Node) => {
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node) || ts.isJsxFragment(node)) hasJsx = true
    if (ts.isCallExpression(node) && /^(redirect|permanentRedirect)$/.test(node.expression.getText())) redirects = true
    ts.forEachChild(node, visit)
  }
  visit(sf)
  return redirects && !hasJsx
}

function listFiles(dir: string, pred: (f: string) => boolean): string[] {
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listFiles(full, pred))
    else if (pred(full)) out.push(full)
  }
  return out
}

const rel = (f: string) => path.relative(ROOT, f).split(path.sep).join('/')

export function routesWithoutH1(): string[] {
  return listFiles(path.join(ROOT, 'app'), (f) => path.basename(f) === 'page.tsx')
    .filter((f) => !isRedirectOnly(f))
    .filter((f) => !routeHasH1(f))
    .map(rel)
    .sort()
}

// --- 2. 名前の無い入力欄 ----------------------------------------------------------------

/** FormControlLabel の control={...} の中にある Checkbox（名前は label から付く） */
function insideFormControlLabelControl(el: JsxTag): boolean {
  let node: ts.Node | undefined = el.parent
  while (node) {
    if (ts.isJsxAttribute(node) && node.name.getText() === 'control') return true
    if (ts.isJsxElement(node) || ts.isSourceFile(node)) return false
    node = node.parent
  }
  return false
}

export function unnamedControls(): string[] {
  const files = [
    ...listFiles(path.join(ROOT, 'app'), (f) => f.endsWith('.tsx')),
    ...listFiles(path.join(ROOT, 'components'), (f) => f.endsWith('.tsx')),
  ]
  const out: string[] = []
  for (const file of files) {
    const sf = parse(file)
    forEachJsxTag(sf, (el) => {
      const name = tagName(el)
      // 呼び出し側から props をまとめて渡す部品は、渡す側で名前を付ける
      if (hasSpread(el)) return
      const line = sf.getLineAndCharacterOfPosition(el.getStart()).line + 1
      const ariaNamed = Boolean(attr(el, 'aria-label') || attr(el, 'aria-labelledby'))
        || objectHasAriaName(el, 'inputProps') || objectHasAriaName(el, 'slotProps')
      if (name === 'TextField' && !attr(el, 'label') && !ariaNamed) out.push(`${rel(file)}:${line} TextField`)
      if (name === 'Checkbox' && !ariaNamed && !insideFormControlLabelControl(el)) out.push(`${rel(file)}:${line} Checkbox`)
      if (name === 'Avatar' && attr(el, 'src') && !attr(el, 'alt')) out.push(`${rel(file)}:${line} Avatar`)
    })
  }
  return out.sort()
}

/** h1〜h6 のどれとして描くか。<hN>、component="hN"、component を付けない Typography の variant="hN" */
function headingLevel(el: JsxTag): number | null {
  const pick = (v: string | null) => {
    const m = v ? /^h([1-6])$/.exec(v) : null
    return m ? Number(m[1]) : null
  }
  const byTag = pick(tagName(el))
  if (byTag) return byTag
  const component = attrString(el, 'component')
  if (component !== null) return pick(component)
  if (attr(el, 'component')) return null // component が式のときは分からない
  return tagName(el) === 'Typography' ? pick(attrString(el, 'variant')) : null
}

/**
 * 1つのファイルの中で、見出しのレベルが飛んでいるもの（例：h1 と h6 だけ、h2 と h4 だけ）。
 * 一番浅いレベルより深いレベルは、1つ浅いレベルもそのファイルにあること。
 * ファイルをまたぐ入れ子（ページの h1 と部品の h2 など）は見ない。
 */
export function filesWithSkippedHeadings(): string[] {
  const files = [
    ...listFiles(path.join(ROOT, 'app'), (f) => f.endsWith('.tsx')),
    ...listFiles(path.join(ROOT, 'components'), (f) => f.endsWith('.tsx')),
  ]
  const out: string[] = []
  for (const file of files) {
    const levels = new Set<number>()
    forEachJsxTag(parse(file), (el) => {
      const lv = headingLevel(el)
      if (lv) levels.add(lv)
    })
    const sorted = [...levels].sort()
    const skipped = sorted.filter((lv) => lv > sorted[0] && !levels.has(lv - 1))
    if (skipped.length) out.push(`${rel(file)} [${sorted.join(',')}]`)
  }
  return out.sort()
}

describe('見出し構造（SOCAIAGENT-1021）', () => {
  it('転送だけのルートを除き、どのルートにも h1 がある', () => {
    expect(routesWithoutH1()).toEqual([])
  })

  it('1つのファイルの中で見出しのレベルが飛ばない', () => {
    expect(filesWithSkippedHeadings()).toEqual([])
  })
})

describe('入力欄の名前（SOCAIAGENT-1021）', () => {
  it('名前の無い TextField・Checkbox と、alt の無い src 付きの Avatar が無い', () => {
    expect(unnamedControls()).toEqual([])
  })
})
