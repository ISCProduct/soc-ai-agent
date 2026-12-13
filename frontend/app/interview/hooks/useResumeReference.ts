import { useEffect, useRef, useState } from 'react'
import { fetchResumeStatus } from '@/lib/resume-reminder'

/** 履歴書の有無の取得状態。'error' は取得に失敗した（有無が分からない） */
export type ResumeAvailability = 'loading' | 'has' | 'none' | 'error'

/**
 * 履歴書の参照の表示と選択（#2274 確認事項 Q2・Q4）。
 * - 履歴書がある、または有無を取得できなかったとき（安全側）は、参照の表示と「参照しない」選択を出す
 * - 取得中・未登録のときは出さない。出していない間は参照しない（サーバーへ true を送らない）
 * active が true になったとき（ロビーに入ったとき）に1回だけ取得する。
 * ロビーを出たあと（面接中）に取得が終わっても反映しない。学生が表示を見ないまま参照が有効にならないようにする。
 */
export function useResumeReference(active: boolean) {
  const [availability, setAvailability] = useState<ResumeAvailability>('loading')
  const [enabled, setEnabled] = useState(true)
  const requestedRef = useRef(false)
  const mountedRef = useRef(true)
  const activeRef = useRef(active)
  activeRef.current = active

  useEffect(() => {
    mountedRef.current = true
    return () => { mountedRef.current = false }
  }, [])
  useEffect(() => {
    if (!active || requestedRef.current) return
    requestedRef.current = true
    const apply = (next: ResumeAvailability) => {
      if (!mountedRef.current) return
      // ロビーを出たあとの結果は捨て、次にロビーへ入ったときに取り直す
      if (!activeRef.current) { requestedRef.current = false; return }
      setAvailability(next)
    }
    fetchResumeStatus()
      .then((s) => apply(s.has_document ? 'has' : 'none'))
      .catch(() => apply('error'))
  }, [active])

  const visible = availability === 'has' || availability === 'error'
  return { visible, enabled, setEnabled, resumeReference: visible && enabled }
}
