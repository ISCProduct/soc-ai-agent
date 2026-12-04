'use client'

import { useCallback, useState } from 'react'
import { authService } from '@/lib/auth'
import { isGoogleAuthUrl } from '@/lib/google-auth-url'

/**
 * Google カレンダー連携の状態と操作（SOCAIAGENT-539 で page-content から分けた）。
 * 状態の取得とコールバックの文言の反映は、ログインを確かめた後に呼び出し側から呼ぶ。
 */
export function useGoogleCalendar() {
  const [connected, setConnected] = useState(false)
  const [disconnecting, setDisconnecting] = useState(false)
  const [message, setMessage] = useState('')
  const [statusError, setStatusError] = useState(false)
  const [statusLoading, setStatusLoading] = useState(true)

  const fetchStatus = useCallback(async () => {
    setStatusLoading(true)
    setStatusError(false)
    try {
      const r = await fetch('/api/google-calendar/status', {
        headers: authService.getUserFetchHeaders(),
      })
      if (r.status === 401) {
        // 未ログイン・セッション切れ時は連携状態を取得しない（エラー表示はしない）
        return
      }
      if (!r.ok) {
        setStatusError(true)
        return
      }
      const d = await r.json()
      setConnected(d.connected === true)
    } catch {
      // 通信障害時は「未連携」と誤表示せず、エラー状態を示す
      setStatusError(true)
    } finally {
      setStatusLoading(false)
    }
  }, [])

  /** 連携のコールバックから戻ったときのクエリ（calendar_connected / calendar_error）を文言にする */
  const applyCallbackParams = useCallback((params: URLSearchParams) => {
    if (params.get('calendar_connected') === '1') {
      setConnected(true)
      setMessage('Googleカレンダーと連携しました')
    } else if (params.get('calendar_error')) {
      setMessage('Googleカレンダーの連携に失敗しました')
    }
  }, [])

  const connect = async () => {
    try {
      // Next.jsプロキシ経由で認証URLを取得し、ブラウザをリダイレクトする
      const res = await fetch('/api/google-calendar/connect', {
        headers: authService.getUserFetchHeaders(),
      })
      if (!res.ok) throw new Error('Failed to get auth URL')
      const data = await res.json()
      if (!isGoogleAuthUrl(data.auth_url)) throw new Error('Unexpected auth URL')
      window.location.href = data.auth_url
    } catch {
      setMessage('Googleカレンダー連携の開始に失敗しました')
    }
  }

  const disconnect = async () => {
    setDisconnecting(true)
    setMessage('')
    try {
      const res = await fetch('/api/google-calendar/disconnect', {
        method: 'DELETE',
        headers: authService.getUserFetchHeaders(),
      })
      if (res.ok) {
        setConnected(false)
        setMessage('Googleカレンダーの連携を解除しました')
      } else {
        setMessage('連携解除に失敗しました')
      }
    } catch {
      setMessage('通信できませんでした。接続を確かめてもう一度お試しください')
    } finally {
      setDisconnecting(false)
    }
  }

  return { connected, disconnecting, message, statusError, statusLoading, fetchStatus, applyCallbackParams, connect, disconnect }
}

export type GoogleCalendar = ReturnType<typeof useGoogleCalendar>
