'use client'

import { useState, useEffect, useCallback, useRef, type MouseEvent } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import { sendAnalysisReport } from '@/lib/api'
import { fetchWithTimeout } from '@/lib/fetch-timeout'
import { authService } from '@/lib/auth'
import { fetchApplyEnabled } from '@/lib/apply-availability'
import { needsLowMatchConfirm } from '@/lib/low-match'
import { buildResultsPath, getResultsSessionContext } from '@/lib/results-navigation'
import {
  GUEST_APPLICATIONS_DISABLED_REASON,
  GUEST_EMAIL_DISABLED_REASON,
} from '@/lib/guest-limits'
import {
  fetchCompanyRelations,
  fetchCompanyMarketInfo,
  type CapitalRelation,
  type CompanyMarketInfo,
} from '@/lib/company/data'
import type {
  AnalysisScores,
  Company,
  SnackbarState,
  SuggestedRole,
  MatchFeedbackVerdict,
  PreferenceSummary,
} from '../types'
import {
  mapAnalysisScores,
  mapRecommendationToCompany,
  parsePreferenceSummary,
} from '../utils'
import {
  FAVORITES_PAGE_SIZE,
  favoritesListUrl,
  readFavoriteCompanyIds,
  readFavoritesTotal,
} from '@/lib/favorites-page'

/**
 * 結果ページのデータ取得・セッション導線・応募/お気に入り/メール操作。
 */
export function useResultsData() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const [companies, setCompanies] = useState<Company[]>([])
  const [favoriteCompanies, setFavoriteCompanies] = useState<Company[]>([])
  const [favoritesOffset, setFavoritesOffset] = useState(0)
  const [favoritesTotal, setFavoritesTotal] = useState(0)
  const [favoritesLoading, setFavoritesLoading] = useState(false)
  const [favoritesError, setFavoritesError] = useState<string | null>(null)
  const favoriteRequest = useRef(0)
  const favoriteCompanyIds = useRef(new Set<string>())
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  // 推薦が0件のときの理由（API の reason）。0件はエラーではないので error とは分ける（#2220）
  const [emptyReason, setEmptyReason] = useState<string | null>(null)
  const [mounted, setMounted] = useState(false)
  const [isProvisional, setIsProvisional] = useState(false)
  const [diagnosisSummary, setDiagnosisSummary] = useState<string | null>(null)
  const [evaluatedCategories, setEvaluatedCategories] = useState<number | null>(null)
  const [minMatchedAxisCount, setMinMatchedAxisCount] = useState<number | null>(null)
  const [diagnosisConfidence, setDiagnosisConfidence] = useState<number | null>(null)
  // 推薦を希望で並べたときの本人の希望（SOCAIAGENT-850）。並べていなければ null
  const [preference, setPreference] = useState<PreferenceSummary | null>(null)
  const [jobSuitabilityComment, setJobSuitabilityComment] = useState('')
  const [suggestedRoles, setSuggestedRoles] = useState<SuggestedRole[]>([])
  const [scoreComment, setScoreComment] = useState('')
  const [analysisScores, setAnalysisScores] = useState<AnalysisScores | null>(null)
  const [analysisError, setAnalysisError] = useState<string | null>(null)
  const [selectedCompany, setSelectedCompany] = useState<Company | null>(null)
  const [detailTab, setDetailTab] = useState(0)
  const [relations, setRelations] = useState<CapitalRelation[]>([])
  const [marketInfo, setMarketInfo] = useState<CompanyMarketInfo[]>([])
  const [diagramLoading, setDiagramLoading] = useState(false)
  const [diagramError, setDiagramError] = useState<string | null>(null)
  const [emailSending, setEmailSending] = useState(false)
  const [favoritingId, setFavoritingId] = useState<number | null>(null)
  const [feedbackingId, setFeedbackingId] = useState<number | null>(null)
  const [resumeConsentTarget, setResumeConsentTarget] = useState<Company | null>(null)
  const [applyingId, setApplyingId] = useState<number | null>(null)
  // 応募を受け付けているか。取得できるまでは閉じている扱い（SOCAIAGENT-403）
  const [applyEnabled, setApplyEnabled] = useState(false)
  // 低マッチ確認ダイアログの対象。null なら非表示（#1028）
  const [lowMatchTarget, setLowMatchTarget] = useState<Company | null>(null)
  const [snackbar, setSnackbar] = useState<SnackbarState>({
    open: false,
    message: '',
    severity: 'success',
  })

  const userId = searchParams.get('user_id')
  const sessionId = searchParams.get('session_id')
  const isGuestUser = authService.getStoredUser()?.is_guest === true
  const analysisAbortRef = useRef<AbortController | null>(null)

  useEffect(() => {
    setMounted(true)
  }, [])

  useEffect(() => {
    if (!mounted) return

    if (userId && sessionId) return

    const context = getResultsSessionContext()
    if (context) {
      router.replace(buildResultsPath(context))
      return
    }

    router.replace('/')
  }, [mounted, userId, sessionId, router])

  const fetchAnalysis = useCallback(async () => {
    if (!sessionId) return
    analysisAbortRef.current?.abort()
    const abortController = new AbortController()
    analysisAbortRef.current = abortController
    setAnalysisError(null)
    // session_id変更時に前セッションの分析テキスト/スコアが新セッションの企業一覧と
    // 並んで残存しないよう、fetch実行前に初期値へリセットする（Issue #949）
    setJobSuitabilityComment('')
    setSuggestedRoles([])
    setScoreComment('')
    setAnalysisScores(null)
    try {
      const res = await fetch(`/api/chat/analysis?session_id=${sessionId}`, {
        headers: authService.getUserFetchHeaders(),
        signal: abortController.signal,
      })
      if (!res.ok) throw new Error('分析データの取得に失敗しました')
      const data = await res.json()
      if (abortController.signal.aborted) return
      if (data?.job_suitability_comment) {
        setJobSuitabilityComment(data.job_suitability_comment)
      }
      if (data?.suggested_roles) {
        setSuggestedRoles(data.suggested_roles)
      }
      if (data?.score_comment) {
        setScoreComment(data.score_comment)
      }
      if (data?.scores) {
        setAnalysisScores(mapAnalysisScores(data.scores))
      }
    } catch (err) {
      if (abortController.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) {
        return
      }
      setAnalysisError('分析データの取得に失敗しました')
    }
  }, [sessionId])

  useEffect(() => {
    if (!mounted || !userId || !sessionId) {
      return
    }

    // #988: session_id変更で古いリクエストがまだ飛んでいる間に新しいリクエストが
    // 始まると、後から解決した古いレスポンスが新しいセッションの表示を上書きして
    // しまうことがあった。ignoreフラグで古いレスポンスの反映を止める。
    let ignore = false

    const fetchCompanies = async () => {
      try {
        setLoading(true)
        // 再フェッチ時に前回の error が残ると一覧が描画されない（Bugbot）
        setError(null)
        setEmptyReason(null)
        void fetchAnalysis()

        const response = await fetchWithTimeout(`/api/chat/recommendations?session_id=${sessionId}&limit=10`, {
          headers: authService.getUserFetchHeaders(),
        })

        if (ignore) return

        if (!response.ok) {
          throw new Error('企業データの取得に失敗しました')
        }

        const data = await response.json()

        if (ignore) return

        setIsProvisional(Boolean(data?.is_provisional))
        setPreference(parsePreferenceSummary(data?.preference))
        setDiagnosisSummary(
          typeof data?.diagnosis_summary === 'string' && data.diagnosis_summary.trim()
            ? data.diagnosis_summary.trim()
            : null,
        )
        setEvaluatedCategories(
          Number.isFinite(Number(data?.evaluated_categories))
            ? Number(data.evaluated_categories)
            : null,
        )
        setMinMatchedAxisCount(
          Number.isFinite(Number(data?.min_matched_axis_count))
            ? Number(data.min_matched_axis_count)
            : null,
        )
        setDiagnosisConfidence(
          Number.isFinite(Number(data?.diagnosis_confidence))
            ? Number(data.diagnosis_confidence)
            : null,
        )

        if (!data || !data.recommendations || !Array.isArray(data.recommendations) || data.recommendations.length === 0) {
          const reason = typeof data?.reason === 'string' && data.reason ? data.reason : 'matching_results_empty'
          if (data?.diagnostics) {
            // 内部指標は画面に出さず、調査用に console へ出すだけにする
            console.debug('[results] empty recommendations diagnostics', data.diagnostics)
          }
          setCompanies([])
          setEmptyReason(reason)
          setLoading(false)
          return
        }

        if (data && data.recommendations && Array.isArray(data.recommendations)) {
          const mappedCompanies: Company[] = data.recommendations.map(
            // eslint-disable-next-line @typescript-eslint/no-explicit-any -- API レスポンス
            (rec: any, index: number) => mapRecommendationToCompany(rec, index),
          )
          setCompanies(mappedCompanies.map((company) => (
            favoriteCompanyIds.current.has(company.id)
              ? { ...company, isFavorited: true }
              : company
          )))
          setError(null)
        } else {
          setError('企業データの形式が正しくありません')
        }
      } catch (err) {
        if (ignore) return
        setError(err instanceof Error ? err.message : '不明なエラー')
      } finally {
        if (!ignore) setLoading(false)
      }
    }

    fetchCompanies()

    return () => {
      ignore = true
    }
  }, [mounted, userId, sessionId, fetchAnalysis])

  // 企業詳細を開いたときに関係図データを取得
  useEffect(() => {
    if (selectedCompany && (detailTab === 1 || detailTab === 2)) {
      const loadDiagramData = async () => {
        if (relations.length === 0 || marketInfo.length === 0) {
          setDiagramLoading(true)
          setDiagramError(null)
          try {
            const [relationsData, marketData] = await Promise.all([
              fetchCompanyRelations(),
              fetchCompanyMarketInfo(),
            ])
            setRelations(relationsData)
            setMarketInfo(marketData)
          } catch (err) {
            setDiagramError(err instanceof Error ? err.message : '関連図データの取得に失敗しました')
          } finally {
            setDiagramLoading(false)
          }
        }
      }
      loadDiagramData()
    }
  }, [selectedCompany, detailTab, relations.length, marketInfo.length])

  const handleSendEmail = async () => {
    const user = authService.getStoredUser()
    if (!user || user.is_guest) {
      setSnackbar({ open: true, message: GUEST_EMAIL_DISABLED_REASON, severity: 'error' })
      return
    }
    if (!userId || !sessionId) return
    setEmailSending(true)
    try {
      const result = await sendAnalysisReport(Number(userId), sessionId)
      setSnackbar({ open: true, message: result.message || '分析レポートを送信しました', severity: 'success' })
    } catch (err) {
      setSnackbar({ open: true, message: err instanceof Error ? err.message : 'メール送信に失敗しました', severity: 'error' })
    } finally {
      setEmailSending(false)
    }
  }

  const handleBack = () => {
    router.push('/')
  }

  const handleReset = () => {
    sessionStorage.removeItem('chatSessionId')
    localStorage.removeItem('currentSessionId')
    router.push('/')
  }

  const loadFavorites = useCallback(async () => {
    const requestId = favoriteRequest.current + 1
    favoriteRequest.current = requestId
    setFavoritesLoading(true)
    setFavoritesError(null)
    let steppingBack = false
    try {
      const res = await fetch(favoritesListUrl(favoritesOffset), {
        headers: authService.getUserFetchHeaders(),
      })
      if (requestId !== favoriteRequest.current) return
      if (!res.ok) {
        setFavoritesError('お気に入りを読み込めませんでした')
        return
      }
      const data = await res.json()
      if (requestId !== favoriteRequest.current) return
      const rows = Array.isArray(data?.recommendations) ? data.recommendations : []
      const mapped: Company[] = rows.map((rec: unknown, index: number) => mapRecommendationToCompany(rec, index))
      // 最後の1社を外すと、そのページは空になる。前の100社へ戻す。
      // 戻るまではハート用のIDを消さない。
      if (mapped.length === 0 && favoritesOffset > 0) {
        steppingBack = true
        setFavoritesOffset((current) => Math.max(0, current - FAVORITES_PAGE_SIZE))
        return
      }
      const ids = readFavoriteCompanyIds(
        data?.favorite_company_ids,
        mapped.map((company) => company.id),
      )
      favoriteCompanyIds.current = new Set(ids)
      setFavoritesTotal(readFavoritesTotal(data?.total, mapped.length))
      setFavoriteCompanies(mapped)
      setCompanies((prev) => prev.map((company) => (
        favoriteCompanyIds.current.has(company.id)
          ? { ...company, isFavorited: true }
          : { ...company, isFavorited: false }
      )))
    } catch {
      if (requestId !== favoriteRequest.current) return
      setFavoritesError('お気に入りを読み込めませんでした')
    } finally {
      if (requestId === favoriteRequest.current && !steppingBack) setFavoritesLoading(false)
    }
  }, [favoritesOffset])

  useEffect(() => {
    if (!mounted || !userId) return
    void loadFavorites()
  }, [mounted, userId, loadFavorites])

  const handleUnfavoriteCompany = async (e: MouseEvent, company: Company) => {
    e.stopPropagation()
    const companyID = Number(company.id)
    if (!companyID || favoritingId !== null) return
    // 読み込み中の一覧が、外した企業を戻さないように世代を進める。
    favoriteRequest.current += 1
    setFavoritesLoading(false)
    setFavoritingId(company.matchId ?? companyID)
    try {
      const res = await fetch('/api/chat/favorites/remove', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify({ company_id: companyID }),
      })
      if (!res.ok) {
        setSnackbar({ open: true, message: 'お気に入りの更新に失敗しました', severity: 'error' })
        return
      }
      favoriteCompanyIds.current.delete(company.id)
      setFavoriteCompanies((prev) => prev.filter((item) => item.id !== company.id))
      setCompanies((prev) => prev.map((item) => (
        item.id === company.id ? { ...item, isFavorited: false } : item
      )))
      setSnackbar({ open: true, message: 'すべての診断のお気に入りから外しました', severity: 'success' })
    } catch {
      setSnackbar({ open: true, message: 'お気に入りの更新に失敗しました', severity: 'error' })
    } finally {
      setFavoritingId(null)
      // 失敗したときは、無効にした取得のまま空一覧で止まらないように取り直す。
      // 成功したときも、サーバーの結果を正にする。
      void loadFavorites()
    }
  }

  // 推薦への「合う／合わない」。同じ判定をもう一度押したら取り消す（SOCAIAGENT-670）
  const handleFeedback = async (e: MouseEvent, company: Company, verdict: MatchFeedbackVerdict) => {
    e.stopPropagation()
    if (!company.matchId || feedbackingId !== null) return
    const next = company.feedback === verdict ? undefined : verdict
    setFeedbackingId(company.matchId)
    try {
      const res = await fetch('/api/chat/match-feedback', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify({ match_id: company.matchId, verdict: next ?? 'none' }),
      })
      if (res.ok) {
        setCompanies((prev) => prev.map((c) => (c.matchId === company.matchId ? { ...c, feedback: next } : c)))
        setSnackbar({
          open: true,
          message: next ? '回答を記録しました。今後の改善に使います' : '回答を取り消しました',
          severity: 'success',
        })
      } else {
        setSnackbar({ open: true, message: '回答の記録に失敗しました', severity: 'error' })
      }
    } catch {
      setSnackbar({ open: true, message: '回答の記録に失敗しました', severity: 'error' })
    } finally {
      setFeedbackingId(null)
    }
  }

  const handleToggleFavorite = async (e: MouseEvent, company: Company) => {
    e.stopPropagation()
    if (favoritingId !== null) return
    // 付いているハートは企業単位で外す。この診断の1行だけ外すと、
    // 別の診断に残ったお気に入りが「お気に入りだけ」と一覧で食い違う。
    if (company.isFavorited) {
      await handleUnfavoriteCompany(e, company)
      return
    }
    if (!company.matchId) return
    setFavoritingId(company.matchId)
    try {
      const res = await fetch('/api/chat/favorite', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify({ match_id: company.matchId }),
      })
      if (res.ok) {
        setCompanies((prev) => prev.map((c) =>
          c.id === company.id ? { ...c, isFavorited: true } : c,
        ))
        setSnackbar({ open: true, message: 'お気に入りに追加しました', severity: 'success' })
        void loadFavorites()
      } else {
        setSnackbar({ open: true, message: 'お気に入りの更新に失敗しました', severity: 'error' })
      }
    } catch {
      setSnackbar({ open: true, message: 'お気に入りの更新に失敗しました', severity: 'error' })
    } finally {
      setFavoritingId(null)
    }
  }

  useEffect(() => {
    if (!mounted) return
    let alive = true
    fetchApplyEnabled(authService.getUserFetchHeaders()).then((enabled) => {
      if (alive) setApplyEnabled(enabled)
    })
    return () => {
      alive = false
    }
  }, [mounted])

  // マッチ度が低い企業は一度確認する(#1028)。ブロックはしない。
  // 応募処理そのものは runApply のまま変えず、前段に確認だけを挟む。
  const handleApply = async (e: MouseEvent, company: Company) => {
    e.stopPropagation()
    const user = authService.getStoredUser()
    if (!user || user.is_guest) {
      setSnackbar({ open: true, message: GUEST_APPLICATIONS_DISABLED_REASON, severity: 'error' })
      return
    }
    if (!applyEnabled || !company.matchId || company.isApplied || applyingId !== null) return
    if (needsLowMatchConfirm(company.matchScore, company.matchedAxisCount)) {
      setLowMatchTarget(company)
      return
    }
    setResumeConsentTarget(company)
  }

  const runApply = async (company: Company) => {
    if (!company.matchId) return null
    setApplyingId(company.matchId)
    try {
      const res = await fetch('/api/applications', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify({
          user_id: Number(userId),
          company_id: Number(company.id),
          match_id: company.matchId,
        }),
      })
      if (res.ok) {
        const data = await res.json()
        setCompanies((prev) => prev.map((c) =>
          c.matchId === company.matchId
            ? { ...c, isApplied: true, applicationId: data.id }
            : c,
        ))
        setSnackbar({
          open: true,
          message: `${company.name} に応募しました`,
          severity: 'success',
          actionHref: '/applications',
          actionLabel: '選考管理を見る',
        })
        return { company_id: Number(company.id), application_id: data.id as number }
      } else {
        // 403 は「受付が閉じた」とは限らない（他人の match への応募もある）。決めつけず取り直す。
        if (res.status === 403) setApplyEnabled(await fetchApplyEnabled(authService.getUserFetchHeaders()))
        let message = '応募に失敗しました'
        try {
          const err = await res.json()
          if (err?.error) message = err.error
        } catch { /* ignore */ }
        setSnackbar({ open: true, message, severity: 'error' })
      }
    } catch {
      setSnackbar({ open: true, message: '応募に失敗しました', severity: 'error' })
    } finally {
      setApplyingId(null)
    }
    return null
  }

  const handleCloseDetail = () => {
    setSelectedCompany(null)
    setDetailTab(0)
  }

  const handleCloseSnackbar = () => {
    setSnackbar((prev) => ({ ...prev, open: false }))
  }

  const navigate = (path: string) => {
    router.push(path)
  }

  return {
    mounted,
    userId,
    sessionId,
    companies,
    favoriteCompanies,
    favoritesTotal,
    favoritesOffset,
    setFavoritesOffset,
    favoritesLoading,
    favoritesError,
    retryFavorites: loadFavorites,
    loading,
    error,
    emptyReason,
    isProvisional,
    diagnosisSummary,
    evaluatedCategories,
    minMatchedAxisCount,
    diagnosisConfidence,
    preference,
    jobSuitabilityComment,
    suggestedRoles,
    scoreComment,
    analysisScores,
    analysisError,
    handleRetryAnalysis: fetchAnalysis,
    selectedCompany,
    setSelectedCompany,
    detailTab,
    setDetailTab,
    relations,
    marketInfo,
    diagramLoading,
    diagramError,
    emailSending,
    favoritingId,
    feedbackingId,
    handleFeedback,
    applyingId,
    applyEnabled,
    snackbar,
    isGuestUser,
    handleSendEmail,
    handleBack,
    handleReset,
    handleToggleFavorite,
    handleUnfavoriteCompany,
    handleApply,
    lowMatchTarget,
    // ダイアログを閉じるだけ。応募APIは呼ばない
    cancelLowMatchApply: () => setLowMatchTarget(null),
    confirmLowMatchApply: () => {
      const target = lowMatchTarget
      setLowMatchTarget(null)
      if (target) setResumeConsentTarget(target)
    },
    resumeConsentTarget,
    closeResumeConsent: () => setResumeConsentTarget(null),
    submitApplication: () => resumeConsentTarget ? runApply(resumeConsentTarget) : Promise.resolve(null),
    handleCloseDetail,
    handleCloseSnackbar,
    navigate,
  }
}
