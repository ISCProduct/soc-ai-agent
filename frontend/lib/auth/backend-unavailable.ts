import { NextResponse } from 'next/server'

/** 企業ログイン系の中継で Backend へ届かなかったときの応答。未認証ルートなので接続先の詳細(detail)は返さない。 */
export function backendUnavailableResponse(): NextResponse {
  return NextResponse.json(
    {
      error: 'Backend に接続できませんでした。時間をおいて再度お試しください。',
      code: 'SERVICE_UNAVAILABLE',
    },
    { status: 503 },
  )
}
