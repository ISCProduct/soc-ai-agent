/** @jest-environment jsdom */

import { act, render, screen, within } from '@testing-library/react'
import { setInterviewSessionActive } from '@/app/interview/sessionChrome'
import { StudentSidebarLayout } from '@/components/layout/StudentSidebarLayout'
import { AUTH_USER_KEY, authService } from '@/lib/auth'

let mockPathname = '/schedule'
jest.mock('next/navigation', () => ({
  usePathname: () => mockPathname,
  useRouter: () => ({ push: jest.fn() }),
}))

const student = { user_id: 1, email: 'student@example.com', name: '旧ユーザー名', is_guest: false }
const sidebar = () => screen.queryByRole('navigation', { name: 'メニュー' })
const visibleName = (name: string) => screen.getAllByText(name).find((label) => !label.closest('[aria-hidden="true"]'))

beforeEach(() => {
  mockPathname = '/schedule'
  window.sessionStorage.clear()
  window.localStorage.clear()
  setInterviewSessionActive(false)
})

afterEach(() => setInterviewSessionActive(false))

it('未ログインと認証画面ではサイドバーを表示しない', async () => {
  const { rerender } = render(<StudentSidebarLayout>本文</StudentSidebarLayout>)
  expect(sidebar()).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'メニューを開く' })).not.toBeInTheDocument()

  mockPathname = '/login'
  rerender(<StudentSidebarLayout>本文</StudentSidebarLayout>)
  await act(() => authService.saveAuth(student))
  expect(sidebar()).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'メニューを開く' })).not.toBeInTheDocument()

  mockPathname = '/schedule'
  rerender(<StudentSidebarLayout>本文</StudentSidebarLayout>)
  expect(sidebar()).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'メニューを開く' })).toBeInTheDocument()
})

it.each(['/', '/correlation-diagram', '/schedule', '/interview', '/privacy'])('%s で共通メニューを1つ表示する', async (pathname) => {
  mockPathname = pathname
  await authService.saveAuth(student)
  render(<StudentSidebarLayout>本文</StudentSidebarLayout>)
  expect(screen.getByRole('button', { name: 'メニューを開く' })).toBeInTheDocument()
  expect(within(screen.getByRole('banner')).getByRole('link', {
    name: 'IT業界キャリアエージェントのホームへ',
  })).toHaveAttribute('href', '/')
})

it('AI面接中はサイドバーを隠し、本文の入力は保持する', async () => {
  mockPathname = '/interview'
  await authService.saveAuth(student)
  render(<StudentSidebarLayout><input aria-label="メモ" defaultValue="入力中のメモ" /></StudentSidebarLayout>)
  const input = screen.getByRole('textbox', { name: 'メモ' })
  expect(sidebar()).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'メニューを開く' })).toBeInTheDocument()

  act(() => setInterviewSessionActive(true))
  expect(sidebar()).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'メニューを開く' })).not.toBeInTheDocument()
  expect(screen.getByRole('textbox', { name: 'メモ' })).toBe(input)

  act(() => setInterviewSessionActive(false))
  expect(sidebar()).toBeInTheDocument()
  expect(screen.getByRole('textbox', { name: 'メモ' })).toHaveValue('入力中のメモ')
})

it('同じ画面で氏名を更新し、別タブのアカウント切り替えで古い氏名を隠す', async () => {
  mockPathname = '/profile'
  await authService.saveAuth(student)
  render(<StudentSidebarLayout>本文</StudentSidebarLayout>)
  expect(visibleName(student.name)).toBeVisible()

  const profile = { ...student, name: '新ユーザー名' }
  await act(() => authService.saveAuth(profile))
  expect(visibleName(profile.name)).toBeVisible()
  expect(screen.queryAllByText(student.name)).toHaveLength(0)

  const newValue = JSON.stringify({ ...profile, user_id: 2 })
  act(() => {
    window.localStorage.setItem(AUTH_USER_KEY, newValue)
    window.dispatchEvent(new StorageEvent('storage', { key: AUTH_USER_KEY, newValue, storageArea: window.localStorage }))
  })
  expect(sidebar()).not.toBeInTheDocument()
  expect(screen.queryAllByText(profile.name)).toHaveLength(0)
})
