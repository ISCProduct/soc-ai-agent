import type { ReactNode } from 'react'
import { requireAdminUser } from '@/lib/auth/server'
import { AdminShell } from '@/components/admin/AdminShell'
import { PageLoading } from '@/components/common/PageLoading'

/**
 * 管理画面の認証を待つ間の表示（#2084）。管理画面の外から初めて開いたとき・再読み込みのときに出る。
 * サイドバーを出す前なので、全画面に表示する。
 */
export function AdminAuthLoading() {
  return <PageLoading message="読み込み中..." />
}

/**
 * 管理者であることを確かめてから、管理画面のシェル（サイドバー）を描く。
 * レイアウトの Suspense の内側に置き、待つ間は AdminAuthLoading を出す。認証を待つ処理がレイアウトの直下にあると、
 * その間は親の app/loading.tsx が使われるため（#2625 のレビュー）。
 */
export async function AdminAuthGate({ children }: { children: ReactNode }) {
  await requireAdminUser()
  return <AdminShell>{children}</AdminShell>
}
