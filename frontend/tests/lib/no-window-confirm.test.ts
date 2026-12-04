import { readdirSync, readFileSync } from 'fs'
import { join, relative, sep } from 'path'

// 破壊的な操作の確認は MUI の Dialog（components/common/ConfirmDialog）で行う（SOCAIAGENT-534）。
// ブラウザ標準の confirm() はスタイルが当たらずテストもできないため、画面に戻さない。
// 以前は対象のファイルを並べていたが、並べ忘れた画面に残っていた（AIBudgetSettings。SOCAIAGENT-731）ので、
// app・components の全体（.ts・.tsx）を調べる。
const ROOT = join(__dirname, '..', '..')

function sourceFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name)
    if (entry.isDirectory()) return entry.name === 'node_modules' ? [] : sourceFiles(path)
    return /\.(ts|tsx)$/.test(entry.name) ? [path] : []
  })
}

const FILES = ['app', 'components'].flatMap((dir) => sourceFiles(join(ROOT, dir)))

// window.confirm( と素の confirm( の両方。onConfirm( などの識別子の一部は含めない
const CONFIRM_CALL = /(?<![\w$])(?:window\.|globalThis\.)?confirm\s*\(/

describe('破壊的な操作で window.confirm を使わない', () => {
  it('app・components のどのファイルにも confirm( の呼び出しが無い', () => {
    // 以前の対象（SOCAIAGENT-534）と、今回の AIBudgetSettings も調べる範囲に入っていること
    const toPosix = (file: string) => relative(ROOT, file).split(sep).join('/')
    const relativePaths = FILES.map(toPosix)
    expect(relativePaths).toEqual(
      expect.arrayContaining([
        'app/schedule/page-content.tsx',
        'app/admin/companies/hooks/useCompanyRowActions.ts',
        'components/admin/CompanyUsersPanel.tsx',
        'components/admin/AIBudgetSettings.tsx',
      ]),
    )
    const found = FILES.filter((file) => CONFIRM_CALL.test(readFileSync(file, 'utf8'))).map(toPosix)
    expect(found).toEqual([])
  })

  it('検査の正規表現が confirm の呼び出しを見つけられる', () => {
    expect("if (!confirm('x')) return").toMatch(CONFIRM_CALL)
    expect('window.confirm(`x`)').toMatch(CONFIRM_CALL)
    expect('onConfirm()').not.toMatch(CONFIRM_CALL)
    expect('handleConfirm ()').not.toMatch(CONFIRM_CALL)
  })
})
