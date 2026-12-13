import { NextRequest, NextResponse } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'
import { rejectCrossSiteSessionPost } from '@/lib/auth/session-request'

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

// 本文を読みながらバイト数を数え、上限を超えたらその場で読むのをやめて null を返す。
// Content-Length が無い・偽っている大きな本文を全量メモリに載せないため。
async function readBodyWithinLimit(request: NextRequest): Promise<string | null> {
  if (!request.body) return ''
  const reader = request.body.getReader()
  const chunks: Uint8Array[] = []
  let total = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    total += value.byteLength
    if (total > MAX_BODY_BYTES) {
      await reader.cancel()
      return null
    }
    chunks.push(value)
  }
  return Buffer.concat(chunks).toString('utf8')
}

// お問い合わせ（SOCAIAGENT-895）。未ログインでも送れる。
// ログイン中なら認証ヘッダーを転送し、Backend が user_id を紐づける。
// IP単位の制限を利用者ごとに効かせるため、実クライアントIPも引き継ぐ（extractUserAuthHeaders が付ける）。
export async function POST(request: NextRequest) {
  // 別サイトのページから（text/plain のフォーム等で）ログイン中の Cookie ごと送らせる経路を塞ぐ
  const rejected = rejectCrossSiteSessionPost(request, 'contact')
  if (rejected) return rejected
  if (Number(request.headers.get('content-length') ?? 0) > MAX_BODY_BYTES) return tooLarge()
  try {
    const body = await readBodyWithinLimit(request)
    if (body === null) return tooLarge()
    const response = await fetch(`${BACKEND_URL}/api/contact`, {
      method: 'POST',
      headers: { ...extractUserAuthHeaders(request), 'Content-Type': 'application/json' },
      body,
    })
    // await して、応答本文の読み取り失敗も下の catch で受ける
    if (response.status === 400) return await buildBadRequestResponse(response)
    return await buildProxyJsonResponse(response)
  } catch (error) {
    // 本文（名前・メールアドレス・問い合わせ内容）はログに出さない
    console.error('Contact proxy error:', error instanceof Error ? error.message : 'unknown')
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
