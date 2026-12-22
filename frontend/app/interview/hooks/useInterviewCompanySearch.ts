import { useCallback, useEffect, useRef, useState } from 'react'
import { FetchTimeoutError, fetchWithTimeout } from '@/lib/fetch-timeout'
import { fetchWebSearchCompanies, WebSearchError, type WebSearchCompany } from '@/lib/interview/web-search'
import type { InterviewCompany } from '../types'

export function useInterviewCompanySearch(loading: boolean) {
  const [allCompanies, setAllCompanies] = useState<InterviewCompany[]>([])
  const [companiesLoading, setCompaniesLoading] = useState(false)
  const [companiesLoadError, setCompaniesLoadError] = useState<string | null>(null)
  const [companiesRefreshKey, setCompaniesRefreshKey] = useState(0)
  const [companySearch, setCompanySearch] = useState('')
  const [companySourceTab, setCompanySourceTab] = useState<'db' | 'web'>('db')
  const [webSearchResults, setWebSearchResults] = useState<WebSearchCompany[]>([])
  const [webSearchLoading, setWebSearchLoading] = useState(false)
  const [webSearchError, setWebSearchError] = useState<string | null>(null)
  const [webSearchRefreshKey, setWebSearchRefreshKey] = useState(0)

  // 直近の検索語と、その取得 Promise（1件だけ）。一覧の表示と開始直前・WEB結果の名前解決が共有し、
  // 同じ語の /api/companies を1回にする（SOCAIAGENT-1032）。失敗した取得は捨てるので、再試行・開始直前の解決では取り直す。
  const lastLoadRef = useRef<{ term: string; promise: Promise<InterviewCompany[]> } | null>(null)

  const loadCompanies = useCallback((term: string): Promise<InterviewCompany[]> => {
    const key = term.trim()
    if (lastLoadRef.current?.term === key) return lastLoadRef.current.promise
    const params = new URLSearchParams({ limit: '50', offset: '0' })
    if (key) params.set('name', key)
    const promise = fetchWithTimeout(`/api/companies?${params}`, { cache: 'no-store' }).then(async (r) => {
      if (!r.ok) throw new Error('企業一覧の取得に失敗しました')
      const data = await r.json()
      const list: InterviewCompany[] = Array.isArray(data?.companies) ? data.companies : []
      return list
    })
    const entry = { term: key, promise }
    lastLoadRef.current = entry
    promise.catch(() => {
      if (lastLoadRef.current === entry) lastLoadRef.current = null
    })
    return promise
  }, [])

  const retryCompaniesLoad = useCallback(() => {
    setCompaniesRefreshKey(k => k + 1)
  }, [])

  const retryWebSearch = useCallback(() => {
    setWebSearchRefreshKey(k => k + 1)
  }, [])

  // 登録企業一覧を取得する。入力がある場合はデバウンスしてサーバー側で絞り込む。
  useEffect(() => {
    if (loading || companySourceTab !== 'db') return
    let cancelled = false
    const timer = setTimeout(async () => {
      setCompaniesLoading(true)
      setCompaniesLoadError(null)
      try {
        const list = await loadCompanies(companySearch)
        // 取得の待ち中に検索語が変わることがある。setState 直前で
        // 再確認して、古い一覧が最新を上書きするのを防ぐ(#1464)。
        if (cancelled) return
        setAllCompanies(list)
      } catch (e) {
        if (cancelled) return
        setCompaniesLoadError(
          e instanceof Error ? e.message : '企業一覧の取得に失敗しました',
        )
        setAllCompanies([])
      } finally {
        if (!cancelled) setCompaniesLoading(false)
      }
    }, companySearch ? 400 : 0)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [loading, companySearch, companySourceTab, companiesRefreshKey, loadCompanies])

  // WEB検索
  // 失敗とヒット0件を必ず区別する。以前はどちらも空配列にしていたため、
  // APIが落ちていても「検索結果が見つかりません」と出て、学生には
  // その企業が存在しないように見えていた(#1447)。
  useEffect(() => {
    if (loading || companySourceTab !== 'web') return
    if (!companySearch.trim()) { setWebSearchResults([]); setWebSearchError(null); return }
    let cancelled = false
    const ac = new AbortController()
    const timer = setTimeout(async () => {
      setWebSearchLoading(true)
      setWebSearchError(null)
      try {
        const results = await fetchWebSearchCompanies(companySearch.trim(), ac.signal)
        // JSON パース中に検索語が変わってクリーンアップが走ったら、
        // この結果は古い。setState 直前で再確認して上書きを防ぐ(#1464)。
        if (cancelled) return
        setWebSearchResults(results)
      } catch (e) {
        if (cancelled || ac.signal.aborted) return
        setWebSearchError(
          e instanceof WebSearchError || e instanceof FetchTimeoutError
            ? e.message
            : '検索できませんでした。しばらくしてからもう一度お試しください。',
        )
        setWebSearchResults([])
      } finally {
        if (!cancelled) setWebSearchLoading(false)
      }
    }, 500)
    return () => { cancelled = true; ac.abort(); clearTimeout(timer) }
  }, [loading, companySearch, companySourceTab, webSearchRefreshKey])

  return {
    allCompanies,
    setAllCompanies,
    companiesLoading,
    companiesLoadError,
    retryCompaniesLoad,
    loadCompanies,
    companySourceTab,
    setCompanySourceTab,
    companySearch,
    setCompanySearch,
    webSearchResults,
    setWebSearchResults,
    webSearchLoading,
    webSearchError,
    retryWebSearch,
  }
}
