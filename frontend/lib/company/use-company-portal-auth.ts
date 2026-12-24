'use client'

import { useCallback, useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import { companyAuthService, isCompanyAuthExpired, type CompanyAuthResponse } from '@/lib/company/auth'
import { redirectCompanyTermsConsent } from '@/lib/terms'

export type CompanyPortalAuth =
  | { status: 'loading' }
  | { status: 'ready'; me: CompanyAuthResponse }
  | { status: 'error'; message: string; retry: () => void }

const FALLBACK_MESSAGE = 'ログイン状態を確認できませんでした。時間をおいて、再読み込みしてください。'

/**
 * 企業ポータルの認証確認（SOCAIAGENT-1016）。
 * 規約の再同意が必要なときはログアウトせず同意画面へ。保存済みユーザーなし・401/403 はログアウトしてサインインへ。5xx・通信失敗はログアウトせず error + retry。
 * ready になるまで呼び出し側はデータ取得・操作の表示をしない。
 */
export function useCompanyPortalAuth(): CompanyPortalAuth {
  const router = useRouter()
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<CompanyPortalAuth>({ status: 'loading' })
  const retry = useCallback(() => {
    setState({ status: 'loading' })
    setAttempt((n) => n + 1)
  }, [])

  useEffect(() => {
    if (!companyAuthService.getStoredUser()) {
      router.replace('/company-portal/sign-in')
      return
    }
    let cancelled = false
    companyAuthService
      .fetchMe()
      .then((me) => {
        if (!cancelled) setState({ status: 'ready', me })
      })
      .catch((e: unknown) => {
        if (cancelled) return
        if (redirectCompanyTermsConsent(e, router.replace)) return
        if (isCompanyAuthExpired(e)) {
          companyAuthService.logout()
          router.replace('/company-portal/sign-in')
          return
        }
        setState({ status: 'error', message: e instanceof Error ? e.message : FALLBACK_MESSAGE, retry })
      })
    return () => {
      cancelled = true
    }
  }, [router, attempt, retry])

  return state
}
