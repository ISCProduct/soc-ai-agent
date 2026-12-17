import { useEffect, useRef, useState } from 'react'
import { interviewApi, type InterviewUtterance } from '@/lib/interview'

export function transcriptElementId(sessionId: number): string {
  return `interview-transcript-${sessionId}`
}

export function utteranceElementId(sessionId: number, utteranceId: number): string {
  return `interview-utterance-${sessionId}-${utteranceId}`
}

export function useInterviewEvidence(sessionId: number, utterances?: InterviewUtterance[], userId?: number) {
  const [sourceUtterances, setSourceUtterances] = useState<InterviewUtterance[] | null>(utterances ?? null)
  const [sourceLoading, setSourceLoading] = useState(false)
  const [sourceError, setSourceError] = useState<string | null>(null)
  const [activeUtteranceId, setActiveUtteranceId] = useState<number | null>(null)
  const sourceRequestId = useRef(0)

  useEffect(() => {
    sourceRequestId.current += 1
    setSourceUtterances(utterances ?? null)
    setSourceLoading(false)
    setActiveUtteranceId(null)
    setSourceError(null)
    return () => {
      sourceRequestId.current += 1
    }
  }, [sessionId, utterances])

  useEffect(() => {
    if (activeUtteranceId === null || sourceUtterances === null) return
    const target = document.getElementById(utteranceElementId(sessionId, activeUtteranceId))
    target?.focus({ preventScroll: true })
    target?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
  }, [activeUtteranceId, sessionId, sourceUtterances])

  const showEvidenceUtterance = async (utteranceId: number) => {
    setActiveUtteranceId(utteranceId)
    setSourceError(null)
    if (sourceUtterances !== null || !userId) return

    const requestId = ++sourceRequestId.current
    setSourceLoading(true)
    try {
      const detail = await interviewApi.getDetail(sessionId, userId)
      if (requestId !== sourceRequestId.current) return
      setSourceUtterances(detail.utterances)
    } catch {
      if (requestId !== sourceRequestId.current) return
      setSourceError('面接ログを取得できませんでした。通信状態を確認して再試行してください。')
    } finally {
      if (requestId === sourceRequestId.current) setSourceLoading(false)
    }
  }

  return { sourceUtterances, sourceLoading, sourceError, activeUtteranceId, showEvidenceUtterance }
}
