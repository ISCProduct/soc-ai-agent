/** @jest-environment jsdom */

import { fireEvent, render, screen, within } from '@testing-library/react'
import { renderToString } from 'react-dom/server'
import { GlobalNavMenu, StudentHeaderActions } from '@/components/layout/GlobalNavMenu'
import { StudentSidebarLayout } from '@/components/layout/StudentSidebarLayout'

let mockPathname = '/applications'
jest.mock('next/navigation', () => ({
  usePathname: () => mockPathname,
  useRouter: () => ({ push: jest.fn() }),
}))

const student = { user_id: 1, email: 'student@example.com', name: 'テストユーザー', is_guest: false, is_admin: false }
const menu = () => screen.queryByRole('button', { name: 'メニューを開く' })
const sharedHeader = (container: HTMLElement) => container.querySelector<HTMLElement>('[data-student-nav-header]')

function Layout() {
  return <StudentSidebarLayout><GlobalNavMenu /></StudentSidebarLayout>
}

beforeEach(() => {
  mockPathname = '/applications'
  window.localStorage.clear()
  window.sessionStorage.clear()
})

it('サーバー描画で共通ヘッダーの領域を確保し、認証が分かるまで操作は表示しない', () => {
  const html = renderToString(<Layout />)
  expect(html).toContain('data-student-nav-header')
  expect(html).not.toContain('メニューを開く')
  expect(html).not.toContain('aria-label="通知"')
})

// 公開画面は未ログインの訪問者が多い。場所を先に取ると、表示直後に帯が出て消え、本文が跳ねる。
it.each(['/privacy', '/contact'])('サーバー描画では公開画面 %s に共通ヘッダーの領域を取らない', (pathname) => {
  mockPathname = pathname
  expect(renderToString(<Layout />)).not.toContain('data-student-nav-header')
})

it('ログイン・ログアウト後の画面遷移で共通ヘッダーを更新する', () => {
  mockPathname = '/login'
  const { container, rerender } = render(<Layout />)
  expect(sharedHeader(container)).not.toBeInTheDocument()

  window.localStorage.setItem('user', JSON.stringify(student))
  mockPathname = '/results'
  rerender(<Layout />)
  expect(sharedHeader(container)).toContainElement(menu())

  window.sessionStorage.clear()
  window.localStorage.clear()
  mockPathname = '/privacy'
  rerender(<Layout />)
  expect(sharedHeader(container)).not.toBeInTheDocument()
})

it('ログイン済みなら /privacy でもメニューボタンを出す', () => {
  mockPathname = '/privacy'
  window.localStorage.setItem('user', JSON.stringify(student))
  render(<Layout />)
  expect(menu()).toBeInTheDocument()
})

it.each(['/', '/correlation-diagram', '/schedule', '/login'])('%s には共通ヘッダーを追加しない', (pathname) => {
  mockPathname = pathname
  window.localStorage.setItem('user', JSON.stringify(student))
  const { container } = render(<Layout />)
  expect(sharedHeader(container)).not.toBeInTheDocument()
})

it('選考スケジュールの操作から共通メニューを開ける', async () => {
  mockPathname = '/schedule'
  window.localStorage.setItem('user', JSON.stringify(student))
  const { container } = render(<StudentSidebarLayout><GlobalNavMenu /><header><StudentHeaderActions /></header></StudentSidebarLayout>)
  expect(sharedHeader(container)).not.toBeInTheDocument()
  const trigger = within(screen.getByRole('banner')).getByRole('button', { name: 'メニューを開く' })
  fireEvent.click(trigger)
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  expect(await screen.findByRole('link', { name: '選考スケジュール' })).toHaveAttribute('aria-current', 'page')
})
