/** @jest-environment jsdom */

import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { AdminShell } from '@/components/admin/AdminShell'
import { authService } from '@/lib/auth'

const push = jest.fn()
jest.mock('next/navigation', () => ({
  usePathname: () => '/admin',
  useRouter: () => ({ push }),
}))

jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: jest.fn().mockResolvedValue({ restricted: true, schools: [] }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    ensureFreshAdminToken: jest.fn(),
    getStoredUser: () => ({ is_admin: true }),
    logout: jest.fn().mockResolvedValue(undefined),
  },
}))

const ensureFreshAdminToken = authService.ensureFreshAdminToken as jest.Mock

/**
 * 教員はログイン後に管理画面へ直行するので、管理画面からログアウトできないと
 * ログアウトする方法が無くなる（SOCAIAGENT-845）。
 */
describe('AdminShell のログアウト', () => {
  afterEach(() => {
    jest.clearAllMocks()
    ;(authService.logout as jest.Mock).mockResolvedValue(undefined)
  })

  it('ログアウトを押すと、セッションを消してログイン画面へ移る', async () => {
    ensureFreshAdminToken.mockResolvedValue(undefined)
    render(<AdminShell><p>管理の本文</p></AdminShell>)
    await screen.findByText('管理の本文')

    fireEvent.click(screen.getByRole('button', { name: 'ログアウト' }))

    expect(authService.logout).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(push).toHaveBeenCalledWith('/login'))
  })

  it('Cookie の削除が終わるまでログイン画面へ移らない', async () => {
    ensureFreshAdminToken.mockResolvedValue(undefined)
    let finish: () => void = () => {}
    ;(authService.logout as jest.Mock).mockReturnValue(new Promise<void>((resolve) => { finish = resolve }))
    render(<AdminShell><p>管理の本文</p></AdminShell>)
    await screen.findByText('管理の本文')

    fireEvent.click(screen.getByRole('button', { name: 'ログアウト' }))
    await Promise.resolve()
    expect(push).not.toHaveBeenCalled()

    finish()
    await waitFor(() => expect(push).toHaveBeenCalledWith('/login'))
  })

  it('管理者セッションを更新できない画面でもログアウトできる', async () => {
    ensureFreshAdminToken.mockRejectedValue(new Error('down'))
    render(<AdminShell><p>管理の本文</p></AdminShell>)
    await screen.findByText(/管理画面の操作が拒否されます/)

    fireEvent.click(screen.getByRole('button', { name: 'ログアウト' }))

    expect(authService.logout).toHaveBeenCalledTimes(1)
  })
})
