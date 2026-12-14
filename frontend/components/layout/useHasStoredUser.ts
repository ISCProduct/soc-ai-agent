'use client'

import { useEffect, useState } from 'react'
import { usePathname } from 'next/navigation'
import { AUTH_USER_CHANGED_EVENT, AUTH_USER_KEY, authService, type User } from '@/lib/auth'

/**
 * ストレージにログイン中の利用者があるか。学生用のナビ（下部ナビ・メニューボタン）を未ログインの訪問者に出さないために使う（#1653・#2222）。
 *
 * セッション Cookie は httpOnly でクライアントから読めないので、ストレージを手掛かりにする。
 * サーバー側（RootLayout）で Cookie を見ると全ルートが動的レンダリングになるため使わない（StudentBottomNav の説明を参照）。
 * 描画の最初（mounted が false の間）は判定しない（サーバーの描画と食い違わないように、どちらも出さない）。
 *
 * この部品は RootLayout にあり、/login でも同じものがマウントされたままになる。ログインは保存の後に
 * router.push で移動する（SPA の遷移）ので、パスが変わるたびに判定し直す（一度だけ読むと、ログインしても
 * 再読み込みまで「未ログイン」のままになる。#2222 のレビュー）。ログアウトも、その後に画面を移るので同じく追える。
 * 氏名などを更新した場合は同じ画面でも反映する。別のタブで利用者が切り替わったら古い情報を隠す。
 */
export function useHasStoredUser(): { mounted: boolean; hasStoredUser: boolean; storedUser: User | null } {
  const pathname = usePathname()
  const [mounted, setMounted] = useState(false)
  const [storedUser, setStoredUser] = useState<User | null>(null)

  useEffect(() => {
    const readStoredUser = () => setStoredUser(authService.getStoredUser({ rejectStaleTab: true }))
    const readAfterStorageChange = (event: StorageEvent) => {
      if (event.key === AUTH_USER_KEY || event.key === null) readStoredUser()
    }
    readStoredUser()
    setMounted(true)
    window.addEventListener(AUTH_USER_CHANGED_EVENT, readStoredUser)
    window.addEventListener('storage', readAfterStorageChange)
    return () => {
      window.removeEventListener(AUTH_USER_CHANGED_EVENT, readStoredUser)
      window.removeEventListener('storage', readAfterStorageChange)
    }
  }, [pathname])

  return { mounted, hasStoredUser: storedUser !== null, storedUser }
}
