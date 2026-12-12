import { NextRequest, NextResponse } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

// Backend の BodyLimit("64K") と揃える。超える本文は Backend へ送らない。
const MAX_BODY_BYTES = 64 * 1024

export const dynamic = 'force-dynamic'

function tooLarge(): NextResponse {
  return NextResponse.json({ error: '送信内容が大きすぎます。', status: 413 }, { status: 413 })
}

// Backend の 400 は {error, code} で、error が利用者向けの理由。
// 共通の整形は本文全体を detail に入れてしまうので、ここで理由だけを detail に入れ直す。
async function buildBadRequestResponse(response: Response): Promise<NextResponse> {
  let reason: string | undefined
  try {
    const data: unknown = await response.json()
    if (typeof data === 'object' && data !== null) {
      const { error } = data as { error?: unknown }
      if (typeof error === 'string' && error.trim()) reason = error.trim()
    }
  } catch {
    // JSON でなければ理由なし（画面は一般の文言を出す）
  }
  return NextResponse.json(
    { error: '入力内容を確認してください。', status: 400, ...(reason ? { detail: reason } : {}) },
    { status: 400 },
  )
}

// お問い合わせ（SOCAIAGENT-895）。未ログインでも送れる。
// ログイン中なら認証ヘッダーを転送し、Backend が user_id を紐づける。
// IP単位の制限を利用者ごとに効かせるため、実クライアントIPも引き継ぐ（extractUserAuthHeaders が付ける）。
export async function POST(request: NextRequest) {
  if (Number(request.headers.get('content-length') ?? 0) > MAX_BODY_BYTES) return tooLarge()
  try {
    const body = await request.text()
    // Content-Length が無い・偽っている場合に備え、読んだ長さでも確かめる
    if (new TextEncoder().encode(body).length > MAX_BODY_BYTES) return tooLarge()
    const response = await fetch(`${BACKEND_URL}/api/contact`, {
      method: 'POST',
      headers: { ...extractUserAuthHeaders(request), 'Content-Type': 'application/json' },
      body,
    })
    if (response.status === 400) return buildBadRequestResponse(response)
    return buildProxyJsonResponse(response)
  } catch (error) {
    // 本文（名前・メールアドレス・問い合わせ内容）はログに出さない
    console.error('Contact proxy error:', error instanceof Error ? error.message : 'unknown')
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
