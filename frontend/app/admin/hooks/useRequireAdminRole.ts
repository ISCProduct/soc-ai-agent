'use client'

import { useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import { authService, type User } from '@/lib/auth'

type RequiredAdminRole = 'admin' | 'adminOrStaff'

/** クライアントでページの表示を分ける。認証と API の認可はサーバーが担う。 */
export function useRequireAdminRole(role: RequiredAdminRole): User | null {
  const router = useRouter()
  // undefined は保存ユーザーの確認前、null は確認済みでユーザーがいない状態。
  const [user, setUser] = useState<User | null>()

  useEffect(() => {
    setUser(authService.getStoredUser())
  }, [])

  const allowedUser = user && (user.is_admin || (role === 'adminOrStaff' && user.is_staff))
    ? user
    : null

  useEffect(() => {
    if (user !== undefined && !allowedUser) router.replace('/')
  }, [user, allowedUser, router])

  return allowedUser
}
