/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import { LoginPage } from '@/components/auth/LoginPage'

jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))

// ログイン画面に教員・職員と企業の採用担当者の入口を案内し、副題で「最適」と断定しない（SOCAIAGENT-1056）
describe('LoginPage の副題と入口の案内', () => {
  it('副題は「4万社の中から、あなたに合いそうな企業を探せます」で、「最適」を含まない', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    expect(screen.getByText('4万社の中から、あなたに合いそうな企業を探せます')).toBeInTheDocument()
    expect(screen.queryByText(/最適/)).not.toBeInTheDocument()
  })

  it('教員・職員もこのページからログインできる旨を出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    expect(screen.getByText('教員・職員の方も、このページからログインできます。')).toBeInTheDocument()
  })

  it('企業ポータルのログインへのリンクを出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    expect(screen.getByRole('link', { name: '企業ポータルのログイン' })).toHaveAttribute('href', '/company-portal/sign-in')
  })
})
