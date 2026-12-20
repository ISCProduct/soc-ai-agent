import { useEffect } from 'react'
import type { WebSearchCompany } from '@/lib/interview/web-search'
import type { SelectionScreenProps } from '../components/selection/types'
import { mergeResolvedCompany, resolveCompanyByName } from '../utils'

const COMPANY_RESOLVE_DEBOUNCE_MS = 400

type Options = Pick<SelectionScreenProps,
  | 'companySourceTab'
  | 'setCompanySourceTab'
  | 'companySearch'
  | 'setCompanySearch'
  | 'allCompanies'
  | 'setAllCompanies'
  | 'setWebSearchResults'
  | 'interviewCompany'
  | 'setInterviewCompany'
  | 'onStartInterview'
>

export function useInterviewCompanySelection({
  companySourceTab,
  setCompanySourceTab,
  companySearch,
  setCompanySearch,
  allCompanies,
  setAllCompanies,
  setWebSearchResults,
  interviewCompany,
  setInterviewCompany,
  onStartInterview,
}: Options) {
  // 入力中の企業名解決は親の一覧取得と同様にデバウンスし、1文字ごとの API 連打を避ける。
  // allCompanies に名前一致がある場合は API を呼ばず、id:0 の仮選択を登録企業へ昇格させる。
  useEffect(() => {
    if (companySourceTab !== 'db') return
    const trimmed = companySearch.trim()
    if (!trimmed) return

    const local = allCompanies.find((c) => c.name === trimmed)
    if (local) {
      setInterviewCompany((prev) => {
        if (prev?.id === local.id && prev.name === local.name) return prev
        // 検索語と違う登録企業をボタンで選んでいるときは、一覧の再取得で検索語側へ戻さない
        if (prev && prev.id > 0 && prev.name !== trimmed) return prev
        return local
      })
      return
    }

    const timer = window.setTimeout(() => {
      void resolveCompanyByName(trimmed).then((resolved) => {
        setInterviewCompany((prev) => mergeResolvedCompany(prev, trimmed, resolved))
      })
    }, COMPANY_RESOLVE_DEBOUNCE_MS)

    return () => window.clearTimeout(timer)
  }, [companySearch, companySourceTab, allCompanies, setInterviewCompany])

  /**
   * デバウンス待機中にロビーへ進むと resolve がキャンセルされ id:0 のまま残るため、
   * 開始直前に登録企業解決を確定する。
   * await 中に選択が変わった場合は stale な結果で上書きしない。
   */
  const handleStartInterview = async () => {
    const trimmed = (companySearch.trim() || interviewCompany?.name || '').trim()
    if (interviewCompany && interviewCompany.id === 0 && trimmed) {
      const local = allCompanies.find((c) => c.name === trimmed)
      const resolved = local ?? await resolveCompanyByName(trimmed, interviewCompany)
      setInterviewCompany((prev) => mergeResolvedCompany(prev, trimmed, resolved))
    }
    // ロビーへ進んだら、未登録の企業名でも確定とみなす（ここでヒントを読みに行く。SOCAIAGENT-1030）
    setInterviewCompany((prev) => (prev?.provisional ? { ...prev, provisional: undefined } : prev))
    onStartInterview()
  }

  function changeSource(source: SelectionScreenProps['companySourceTab']) {
    setCompanySourceTab(source)
    if (source === 'db') setWebSearchResults([])
    else setAllCompanies([])
  }

  function changeSearch(value: string) {
    const previous = companySearch.trim()
    setCompanySearch(value)
    if (companySourceTab !== 'db') return
    if (value.trim()) {
      const local = allCompanies.find((c) => c.name === value.trim())
      if (local) {
        setInterviewCompany(local)
      } else {
        // 即時は id=0 の仮選択。DB 解決は上記 useEffect でデバウンス。
        // 入力途中なので、確定するまで面接傾向のヒントは読みに行かない（SOCAIAGENT-1030）
        setInterviewCompany({ id: 0, name: value.trim(), provisional: true })
      }
      return
    }
    // 空にしたら、入力から作られた選択（id:0 の仮選択、または名前が直前の検索語と同じもの）を外す。
    // ボタンで選んだ企業（名前が検索語と違う）は残す。
    setInterviewCompany((prev) => (prev && (prev.id === 0 || prev.name === previous) ? null : prev))
  }

  function selectWebCompany(result: WebSearchCompany) {
    setCompanySearch(result.name)
    const local = allCompanies.find((c) => c.name === result.name)
    if (local) {
      setInterviewCompany({ ...local, description: result.description })
      return
    }
    setInterviewCompany({ id: 0, name: result.name, description: result.description })
    void resolveCompanyByName(result.name, { description: result.description }).then((resolved) => {
      setInterviewCompany((prev) =>
        mergeResolvedCompany(prev, result.name, resolved),
      )
    })
  }

  return { changeSource, changeSearch, selectWebCompany, handleStartInterview }
}
