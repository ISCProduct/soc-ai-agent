/**
 * @jest-environment jsdom
 */
// SOCAIAGENT-1055: 画面ごとに違っていた呼び名をそろえる
import { render, screen } from '@testing-library/react'
import ja from '@/messages/ja.json'
import { ResumePageHeader } from '@/app/resume/components/ResumePageHeader'
import EsRewriteHeader from '@/app/es-rewrite/components/EsRewriteHeader'
import { QUESTION_TYPES } from '@/app/es-rewrite/types'
import { displayQuestionType } from '@/lib/es-templates'
import { ADMIN_NAV } from '@/lib/admin/nav'

jest.mock('next/link', () => ({
  __esModule: true,
  default: ({ href, children, ...rest }: { href: string; children: React.ReactNode }) => (
    <a href={href} {...rest}>{children}</a>
  ),
}))

const headerProps = {
  step: 1 as const,
  prefilledCompany: '',
  prefilledIndustry: '',
  fileName: '',
  targetLabel: '',
  candidateLabel: '',
  onReset: () => {},
}

describe('履歴書レビューと ES添削・リライト', () => {
  test('サイドバーの名前と各画面の見出しが一致する', () => {
    render(<ResumePageHeader phase="input" {...headerProps} />)
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(ja.nav.sidebar.resume)
    render(<EsRewriteHeader onBack={() => {}} />)
    expect(screen.getAllByRole('heading', { level: 1 })[1]).toHaveTextContent(ja.nav.sidebar.esRewrite)
    expect(ja.nav.sidebar.resume).toBe('履歴書レビュー')
    expect(ja.nav.sidebar.esRewrite).toBe('ES添削・リライト')
  })

  test('/resume の入力画面に役割の一文と /es-rewrite へのリンクがある', () => {
    render(<ResumePageHeader phase="input" {...headerProps} />)
    expect(screen.getByText(/履歴書の PDF を読み込み、全体を見直します。/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'ES添削・リライト' })).toHaveAttribute('href', '/es-rewrite')
  })

  test('/resume の結果画面では役割の一文を出さない', () => {
    render(<ResumePageHeader phase="result" {...headerProps} />)
    expect(screen.queryByRole('link', { name: 'ES添削・リライト' })).not.toBeInTheDocument()
  })

  test('/es-rewrite に役割の一文と /resume へのリンクがある', () => {
    render(<EsRewriteHeader onBack={() => {}} />)
    expect(screen.getByText(/ES の設問ごとに文章を貼り付けて、添削や書き直しをします。/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '履歴書レビュー' })).toHaveAttribute('href', '/resume')
  })
})

describe('設問の種類はガクチカに一本化する', () => {
  test('選択肢に学チカはなく、ガクチカがある', () => {
    expect(QUESTION_TYPES).toEqual(['志望動機', '自己PR', 'ガクチカ', 'その他'])
  })

  test.each([
    ['学チカ', 'ガクチカ'],
    ['ガクチカ', 'ガクチカ'],
    ['志望動機', '志望動機'],
    ['知らない種類', '知らない種類'],
    ['constructor', 'constructor'],
  ])('保存済みの %s は %s と表示する', (stored, shown) => {
    expect(displayQuestionType(stored)).toBe(shown)
  })
})

test('教員のメニューは「学生の傾向分析」', () => {
  const titles = ADMIN_NAV.flatMap((g) => g.items).map((i) => i.title)
  expect(titles).toContain('学生の傾向分析')
  expect(titles).not.toContain('生徒の傾向分析')
})
