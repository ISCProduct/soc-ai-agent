/** @jest-environment jsdom */

import { renderHook } from '@testing-library/react'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { authService, type User } from '@/lib/auth'

const mockReplace = jest.fn()

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: mockReplace }),
}))

jest.mock('@/lib/auth', () => ({
  authService: { getStoredUser: jest.fn() },
}))

const baseUser: User = {
  user_id: 1,
  email: 'test@example.com',
  name: 'テストユーザー',
  is_guest: false,
}

describe('useRequireAdminRole', () => {
  beforeEach(() => jest.clearAllMocks())

  it.each([
    { label: '管理者', user: { ...baseUser, is_admin: true }, admin: true, adminOrStaff: true },
    { label: '職員', user: { ...baseUser, role: 'staff', is_staff: true }, admin: false, adminOrStaff: true },
    { label: '教員（職員権限あり）', user: { ...baseUser, role: 'teacher', is_staff: true }, admin: false, adminOrStaff: true },
    { label: '教員（職員権限なし）', user: { ...baseUser, role: 'teacher' }, admin: false, adminOrStaff: false },
    { label: '学生', user: { ...baseUser, role: 'student' }, admin: false, adminOrStaff: false },
    { label: '保存ユーザーなし', user: null, admin: false, adminOrStaff: false },
  ] satisfies { label: string; user: User | null; admin: boolean; adminOrStaff: boolean }[])(
    '$label の判定を両方のロール条件で確認する',
    ({ user, admin, adminOrStaff }) => {
      jest.mocked(authService.getStoredUser).mockReturnValue(user)

      for (const [role, allowed] of [['admin', admin], ['adminOrStaff', adminOrStaff]] as const) {
        mockReplace.mockClear()
        const { result, unmount } = renderHook(() => useRequireAdminRole(role))
        expect(result.current).toBe(allowed ? user : null)
        if (allowed) {
          expect(mockReplace).not.toHaveBeenCalled()
        } else {
          expect(mockReplace).toHaveBeenCalledTimes(1)
          expect(mockReplace).toHaveBeenCalledWith('/')
        }
        unmount()
      }
    },
  )
})
