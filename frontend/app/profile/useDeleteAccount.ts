'use client'

import { useState } from 'react'
import { useRouter } from 'next/navigation'
import { authService } from '@/lib/auth'

/** 退会の確認ダイアログの状態と、退会の実行（SOCAIAGENT-539 で page-content から分けた） */
export function useDeleteAccount() {
  const router = useRouter()
  const [open, setOpen] = useState(false)
  const [error, setError] = useState('')
  const [deleting, setDeleting] = useState(false)

  const confirm = async () => {
    setDeleting(true)
    setError('')
    try {
      const res = await fetch('/api/auth/account', {
        method: 'DELETE',
        headers: authService.getUserFetchHeaders(),
      })
      if (!res.ok) {
        // 応答本文はサーバー内部の文言を含みうるので出さない
        setError('退会できませんでした。時間をおいてもう一度お試しください')
        return
      }
      authService.logout?.()
      router.replace('/login?deleted=1')
    } catch {
      setError('退会できませんでした。通信を確かめてもう一度お試しください')
    } finally {
      setDeleting(false)
    }
  }

  return {
    open,
    error,
    dismissError: () => setError(''),
    deleting,
    openDialog: () => setOpen(true),
    close: () => {
      setOpen(false)
      setError('')
    },
    confirm,
  }
}
