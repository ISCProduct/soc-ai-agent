'use client'

import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'next/navigation'
import { authService } from '@/lib/auth'
import { userFacingApiMessage } from '@/lib/user-facing-error'
import type { WeightScore } from '@/components/feedback/ScoreUpdateBanner'
import type { CompanyCandidate, EarlyScore, ReviewProgress, ReviewResult } from '../types'
import {
  isAnnotatedPdfResponse,
  mapDbCompanyResults,
  mapWebSearchResults,
  parseApiErrorMessage,
} from '../utils'

// BE が本文を返さないときの既定の文言（画面にそのまま出る）
const MSG_UPLOAD_FAILED = '書類のアップロードに失敗しました'
const MSG_REVIEW_FAILED = 'レビューに失敗しました。時間をおいてもう一度お試しください。'
const MSG_DOWNLOAD_FAILED = '注釈つきPDFのダウンロードに失敗しました'

function userFacingMessage(message: unknown): string {
  const text = typeof message === 'string' ? message.trim() : ''
  return text !== '' && text.length <= 200 ? text : MSG_REVIEW_FAILED
}

const CONNECTION_FAILURE = /Failed to (fetch|connect to backend)/

/** ブラウザやプロキシの英語（Failed to fetch / Failed to connect to backend）は出さない。 */
function messageFromFailure(err: unknown, fallback: string): string {
  if (err instanceof TypeError) return fallback
  if (err instanceof Error) {
    if (CONNECTION_FAILURE.test(err.message)) return fallback
    return err.message || fallback
  }
  return fallback
}

/**
 * 履歴書ファイルの上限。本文全体の上限（Backend の BodyLimit 32M・next.config の proxyClientMaxBodySize 32mb）は
 * multipart の境界やほかの項目も含むので、ファイルは余白を取って 30MB までにする
 */
const MAX_RESUME_UPLOAD_BYTES = 30 * 1024 * 1024

/**
 * 履歴書レビューページの state・副作用・イベントハンドラ。
 */
export function useResumePage() {
  const searchParams = useSearchParams()
  const [userId, setUserId] = useState('')
  const [sessionId, setSessionId] = useState('')
  const [sourceType, setSourceType] = useState('pdf')
  const [sourceUrl, setSourceUrl] = useState('')
  const [companyName, setCompanyName] = useState('')
  const [companyQuery, setCompanyQuery] = useState('')
  const [companyCandidates, setCompanyCandidates] = useState<CompanyCandidate[]>([])
  const [companyValidated, setCompanyValidated] = useState(false)
  const [companySearchLoading, setCompanySearchLoading] = useState(false)
  const [companySearchError, setCompanySearchError] = useState('')
  const [selectedCompanyMeta, setSelectedCompanyMeta] = useState<CompanyCandidate | null>(null)
  const [jobOnlyTitle, setJobOnlyTitle] = useState('')
  const [companyJobTitle, setCompanyJobTitle] = useState('')
  const [candidateType, setCandidateType] = useState('new_grad')
  const [file, setFile] = useState<File | null>(null)
  const [documentId, setDocumentId] = useState<number | null>(null)
  const [loading, setLoading] = useState(false)
  const [reviewLoading, setReviewLoading] = useState(false)
  const [uploadError, setUploadError] = useState('')
  const [reviewError, setReviewError] = useState('')
  const [reviewInterrupted, setReviewInterrupted] = useState(false)
  const [reviewProgress, setReviewProgress] = useState<ReviewProgress | null>(null)
  const [earlyScore, setEarlyScore] = useState<EarlyScore | null>(null)
  // 応募先の決め方: 企業を選ぶ / 職種だけで見る
  const [targetMode, setTargetMode] = useState<'company' | 'job'>('company')
  const jobTitle = targetMode === 'company' ? companyJobTitle : jobOnlyTitle
  const setJobTitle = targetMode === 'company' ? setCompanyJobTitle : setJobOnlyTitle
  // ファイル選択・URL入力のたびに増やし、読み込みを自動で始める合図にする
  const [uploadTick, setUploadTick] = useState(0)
  const [annotateError, setAnnotateError] = useState('')
  const [review, setReview] = useState<ReviewResult | null>(null)
  const [ragReport, setRagReport] = useState('')
  const [scoresBefore, setScoresBefore] = useState<WeightScore[] | null>(null)
  const [scoresAfter, setScoresAfter] = useState<WeightScore[] | null>(null)
  const reviewAbortRef = useRef<AbortController | null>(null)
  // 企業検索の世代。遅れて届いた古い応答で、新しい結果や選択を上書きしない
  const searchSeqRef = useRef(0)

  const prefilledCompany = searchParams.get('company_name') || ''
  const prefilledIndustry = searchParams.get('industry') || ''

  const checkAnnotatedPdfAvailable = async (id: number) => {
    try {
      const response = await fetch(`/api/resume/annotated?document_id=${id}`, {
        headers: { Range: 'bytes=0-0', ...authService.getUserFetchHeaders() },
      })
      if (!response.ok) return false
      return isAnnotatedPdfResponse(
        response.headers.get('content-type') || '',
        response.headers.get('content-disposition') || '',
        response.status,
        response.headers.get('content-length'),
        response.headers.get('content-range'),
      )
    } catch {
      return false
    }
  }

  useEffect(() => {
    const user = authService.getStoredUser()
    if (user?.user_id) {
      setUserId(String(user.user_id))
    }
    if (typeof window !== 'undefined') {
      const storedSession =
        sessionStorage.getItem('chatSessionId') ||
        localStorage.getItem('currentSessionId') ||
        ''
      setSessionId(storedSession)
    }
    if (prefilledCompany) {
      setCompanyName(prefilledCompany)
      setCompanyQuery(prefilledCompany)
      setCompanyValidated(false)
      setSelectedCompanyMeta(null)
      setCompanyJobTitle('')
    }
  }, [prefilledCompany])

  useEffect(() => {
    return () => {
      reviewAbortRef.current?.abort()
    }
  }, [])

  const selectCompany = (candidate: CompanyCandidate) => {
    const sameCompany = selectedCompanyMeta?.company_id === candidate.company_id &&
      selectedCompanyMeta?.name === candidate.name && selectedCompanyMeta?.source === candidate.source
    if (!sameCompany) {
      setCompanyJobTitle('')
    }
    setCompanyName(candidate.name)
    setCompanyQuery(candidate.name)
    setCompanyValidated(true)
    setSelectedCompanyMeta(candidate)
    setCompanySearchError('')
  }

  const clearSelectedCompany = () => {
    setCompanyName('')
    setCompanyQuery('')
    setCompanyValidated(false)
    setSelectedCompanyMeta(null)
    setCompanyJobTitle('')
    setCompanyCandidates([])
    setCompanySearchError('')
  }

  const handleCompanyQueryChange = (value: string) => {
    setCompanyQuery(value)
    setCompanyValidated(false)
    setSelectedCompanyMeta(null)
    setCompanyJobTitle('')
    setCompanyName('')
  }

  const handleSearchCompanies = async (includeWebSearch: boolean) => {
    const q = companyQuery.trim()
    if (!q) {
      setCompanySearchError('企業名を入力してください')
      return
    }
    const seq = ++searchSeqRef.current
    const stale = () => seq !== searchSeqRef.current
    setCompanySearchLoading(true)
    setCompanySearchError('')
    setCompanyCandidates([])
    try {
      if (!includeWebSearch) {
        const res = await fetch(`/api/companies?name=${encodeURIComponent(q)}&limit=5`, { cache: 'no-store' })
        if (!res.ok) {
          const errText = await res.text()
          throw new Error(parseApiErrorMessage(errText, '企業の検索に失敗しました'))
        }
        const data = await res.json()
        if (stale()) return
        const list = mapDbCompanyResults(data)
        setCompanyCandidates(list)
        if (list.length === 0) {
          setCompanySearchError('掲載企業の中に見つかりませんでした。「Webから探す」をお試しください')
        }
        return
      }

      // WEB: 候補一覧 API（DB優先 + WEB補完）。単体 validate より候補選択しやすい
      const res = await fetch(`/api/companies/web-search?q=${encodeURIComponent(q)}`, { cache: 'no-store' })
      const data = await res.json().catch(() => ({}))
      if (stale()) return
      if (!res.ok) {
        throw new Error(parseApiErrorMessage(JSON.stringify(data), 'Web検索に失敗しました'))
      }
      const list = mapWebSearchResults(data)
      setCompanyCandidates(list)
      if (list.length === 0) {
        setCompanyValidated(false)
        setSelectedCompanyMeta(null)
        setCompanyName('')
        setCompanySearchError('候補が見つかりませんでした。企業名を変えて再検索するか、職種のみでレビューしてください')
      }
    } catch (err) {
      if (stale()) return
      setCompanySearchError(err instanceof Error ? err.message : '企業検索に失敗しました')
    } finally {
      if (!stale()) setCompanySearchLoading(false)
    }
  }

  const handleUpload = async () => {
    // ファイルもURLも無い状態で送ると、バックエンドの分かりにくいエラーがそのまま
    // 表示される。リクエストを投げる前にフロント側で弾く（#1055）。
    // 既存のレビュー結果もクリアしない（アップロードは開始されていないため）。
    if (!file && !sourceUrl.trim()) {
      setUploadError('ファイルを選択するかURLを入力してください')
      return
    }
    // 本文全体の上限（32MB）を超えると、届く前に英語の 413 や壊れたフォームの 400 で落ちる。送る前に日本語で止める（SOCAIAGENT-844）
    if (file && file.size > MAX_RESUME_UPLOAD_BYTES) {
      setUploadError('ファイルが大きすぎます（上限 30MB）。ページ数を減らすか、画質を下げて保存し直してください')
      return
    }

    // 別文書の再アップロード時、直前のレビュー結果の残存や
    // 進行中ストリームによる上書きを防ぐため、レビュー関連stateを初期化する
    reviewAbortRef.current?.abort()
    setUploadError('')
    setDocumentId(null)
    setReview(null)
    setRagReport('')
    setScoresBefore(null)
    setScoresAfter(null)
    setAnnotateError('')
    setReviewError('')
    setReviewInterrupted(false)
    setEarlyScore(null)
    setReviewLoading(false)
    setLoading(true)
    try {
      if (!userId) {
        throw new Error('user_id が取得できません。ログインしてください。')
      }
      const formData = new FormData()
      formData.append('user_id', userId)
      if (sessionId) {
        formData.append('session_id', sessionId)
      }
      formData.append('source_type', sourceType)
      if (sourceUrl) {
        formData.append('source_url', sourceUrl)
      }
      if (file) {
        formData.append('file', file)
      }

      const response = await fetch('/api/resume/upload', {
        method: 'POST',
        headers: authService.getUserFetchHeaders(),
        body: formData,
      })
      if (!response.ok) {
        const errText = await response.text()
        const status = response.status
        if (status === 401 || status === 403) {
          throw new Error(userFacingApiMessage(status, errText))
        }
        const parsed = parseApiErrorMessage(errText, MSG_UPLOAD_FAILED)
        throw new Error(CONNECTION_FAILURE.test(parsed) ? MSG_UPLOAD_FAILED : parsed)
      }
      const data = await response.json()
      setDocumentId(data?.document?.id ?? null)
    } catch (err) {
      setUploadError(messageFromFailure(err, MSG_UPLOAD_FAILED))
    } finally {
      setLoading(false)
    }
  }

  // ファイルを選んだら、そのまま読み込む（ボタンを別に押させない）
  useEffect(() => {
    if (uploadTick > 0) void handleUpload()
    // handleUpload は毎回作り直されるので、合図（uploadTick）だけを見る
  }, [uploadTick])

  const selectFile = (selected: File) => {
    setSourceType(selected.name.toLowerCase().endsWith('.docx') ? 'docx' : 'pdf')
    setSourceUrl('')
    setFile(selected)
    setUploadTick((t) => t + 1)
  }

  const loadFromUrl = (url: string) => {
    setSourceType('google_docs')
    setSourceUrl(url)
    setFile(null)
    setUploadTick((t) => t + 1)
  }

  /** 書類を選び直す・別の書類をレビューする。レビューの途中なら止める。 */
  const resetDocument = () => {
    reviewAbortRef.current?.abort()
    setDocumentId(null)
    setFile(null)
    setSourceUrl('')
    setUploadError('')
    setReview(null)
    setRagReport('')
    setScoresBefore(null)
    setScoresAfter(null)
    setAnnotateError('')
    setReviewError('')
    setReviewInterrupted(false)
    setEarlyScore(null)
    setReviewLoading(false)
  }

  /** 読み取りを中止して入力に戻る。書類と応募先の入力は残す。 */
  const cancelReview = () => {
    reviewAbortRef.current?.abort()
    setRagReport('')
    setReviewError('')
    setReviewInterrupted(false)
    setEarlyScore(null)
    setReviewLoading(false)
  }

  const chooseTargetMode = (mode: 'company' | 'job') => {
    setTargetMode(mode)
    if (mode === 'job') clearSelectedCompany()
  }

  const handleReview = async () => {
    if (!documentId) {
      setReviewError('document_id が未設定です')
      return
    }
    if (!companyName.trim() && !jobTitle.trim()) {
      setReviewError('企業名が未入力の場合は応募職種を入力してください')
      return
    }
    if (companyName.trim() && !companyValidated) {
      setReviewError('企業を検索して候補から選ぶか、「Webから探す」を実行してください')
      return
    }

    reviewAbortRef.current?.abort()
    const abortController = new AbortController()
    reviewAbortRef.current = abortController

    setReviewError('')
    setReviewInterrupted(false)
    setAnnotateError('')
    setReview(null)
    setRagReport('')
    setScoresAfter(null)
    setReviewProgress(null)
    setEarlyScore(null)
    setReviewLoading(true)

    if (userId && sessionId) {
      try {
        const res = await fetch(`/api/user/weight-scores?session_id=${encodeURIComponent(sessionId)}`, {
          signal: abortController.signal,
        })
        const data = await res.json()
        setScoresBefore(data.weight_scores ?? null)
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') {
          setReviewLoading(false)
          return
        }
        /* ignore */
      }
    }

    try {
      const response = await fetch(`/api/resume/review/stream?document_id=${documentId}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify({
          company_name: companyName,
          job_title: jobTitle,
          candidate_type: candidateType,
        }),
        signal: abortController.signal,
      })

      if (!response.ok || !response.body) {
        const errText = await response.text()
        const status = response.status
        // 401/403 はログイン案内。それ以外の 4xx 本文（forbidden など）は出さず既定文言にする
        if (status === 401 || status === 403) {
          throw new Error(userFacingApiMessage(status, errText))
        }
        if (status >= 400 && status < 500) {
          throw new Error(MSG_REVIEW_FAILED)
        }
        const parsed = parseApiErrorMessage(errText, MSG_REVIEW_FAILED)
        throw new Error(CONNECTION_FAILURE.test(parsed) ? MSG_REVIEW_FAILED : parsed)
      }

      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      // complete / error を受け取らずに閉じたら中断として扱う
      let sawTerminal = false

      while (true) {
        if (abortController.signal.aborted) {
          await reader.cancel().catch(() => undefined)
          break
        }

        const { done, value } = await reader.read()
        if (done) break

        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop() ?? ''

        for (const line of lines) {
          if (!line.startsWith('data: ')) continue

          let data: {
            type?: string
            text?: string
            // complete は完全な review、partial は score / item_scores_json / summary だけ。値は使う前に型を確かめる
            review?: Partial<Record<keyof ReviewResult['review'], unknown>>
            items?: ReviewResult['items']
            annotated_available?: boolean
            format_findings?: ReviewResult['format_findings']
            message?: string
            stage?: number
            percent?: number
          }
          try {
            data = JSON.parse(line.slice(6))
          } catch {
            // 不完全・不正な行はスキップ
            continue
          }

          if (data.type === 'progress') {
            if (Number.isInteger(data.stage) && Number.isFinite(data.percent)) {
              const next = { stage: data.stage as number, percent: Math.round(Math.min(100, Math.max(0, data.percent as number))) }
              // 届く順が前後しても、％と段階は逆戻りさせない
              setReviewProgress((prev) => (prev && (next.percent < prev.percent || next.stage < prev.stage) ? prev : next))
            }
          } else if (data.type === 'partial') {
            // 指摘より先に届く。数値でなければ捨て、complete を待つ（知らない形は無視）
            const r = data.review
            if (r && typeof r.score === 'number' && Number.isFinite(r.score)) {
              setEarlyScore({
                score: r.score,
                itemScoresJson: typeof r.item_scores_json === 'string' ? r.item_scores_json : null,
                summary: typeof r.summary === 'string' ? r.summary : '',
              })
            }
          } else if (data.type === 'chunk') {
            setRagReport((prev) => prev + (data.text ?? ''))
          } else if (data.type === 'complete') {
            sawTerminal = true
            const backendAnnotated = data.annotated_available === true
            const annotatedAvailable = backendAnnotated || (documentId ? await checkAnnotatedPdfAvailable(documentId) : false)
            if (abortController.signal.aborted) return
            setReview({
              review: data.review as unknown as ReviewResult['review'],
              items: data.items ?? [],
              annotated_available: annotatedAvailable,
              format_findings: data.format_findings,
            })
            if (userId && sessionId) {
              try {
                const res = await fetch(`/api/user/weight-scores?session_id=${encodeURIComponent(sessionId)}`, {
                  signal: abortController.signal,
                })
                const scoreData = await res.json()
                if (!abortController.signal.aborted) {
                  setScoresAfter(scoreData.weight_scores ?? null)
                }
              } catch (err) {
                if (err instanceof DOMException && err.name === 'AbortError') return
                /* ignore */
              }
            }
          } else if (data.type === 'annotate_error') {
            setAnnotateError(String(data.message ?? ''))
          } else if (data.type === 'error') {
            sawTerminal = true
            // Backend は利用者向けの文言だけを送る（内部の例外文は固定文言にしてある）。空のときだけ固定文言にする
            throw new Error(userFacingMessage(data.message))
          }
        }
      }

      if (!sawTerminal && !abortController.signal.aborted) {
        setReviewInterrupted(true)
      }
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        return
      }
      setReviewError(messageFromFailure(err, MSG_REVIEW_FAILED))
    } finally {
      if (!abortController.signal.aborted) {
        // complete・error・中断のどれでも先出しは消す（最終結果かエラー表示に置き換わる）
        setEarlyScore(null)
        setReviewLoading(false)
      }
    }
  }

  const handleDownload = () => {
    if (!documentId) {
      // 結果画面でも見えるよう annotateError に入れる（reviewError は入力画面にしか出ない）
      setAnnotateError('書類が見つかりません。もう一度アップロードしてください')
      return
    }
    void (async () => {
      try {
        setAnnotateError('')
        const response = await fetch(`/api/resume/annotated?document_id=${documentId}`, {
          headers: authService.getUserFetchHeaders(),
        })
        if (!response.ok) {
          const errText = await response.text()
          const status = response.status
          if (status === 401 || status === 403) {
            throw new Error(userFacingApiMessage(status, errText))
          }
          const parsed = parseApiErrorMessage(errText, MSG_DOWNLOAD_FAILED)
          throw new Error(CONNECTION_FAILURE.test(parsed) ? MSG_DOWNLOAD_FAILED : parsed)
        }
        const blob = await response.blob()
        const url = URL.createObjectURL(blob)
        window.open(url, '_blank')
        setTimeout(() => URL.revokeObjectURL(url), 60_000)
      } catch (err) {
        setAnnotateError(messageFromFailure(err, MSG_DOWNLOAD_FAILED))
      }
    })()
  }

  return {
    prefilledCompany,
    prefilledIndustry,
    sourceType,
    setSourceType,
    sourceUrl,
    setSourceUrl,
    file,
    setFile,
    loading,
    uploadError,
    dismissUploadError: () => setUploadError(''),
    documentId,
    handleUpload,
    companyQuery,
    handleCompanyQueryChange,
    companyName,
    companyValidated,
    companySearchLoading,
    companySearchError,
    selectedCompanyMeta,
    companyCandidates,
    selectCompany,
    clearSelectedCompany,
    handleSearchCompanies,
    jobTitle,
    setJobTitle,
    candidateType,
    setCandidateType,
    reviewLoading,
    reviewError,
    reviewInterrupted,
    reviewProgress,
    earlyScore,
    targetMode,
    chooseTargetMode,
    selectFile,
    loadFromUrl,
    resetDocument,
    cancelReview,
    review,
    ragReport,
    handleReview,
    scoresBefore,
    scoresAfter,
    annotateError,
    handleDownload,
  }
}
