import { NextRequest, NextResponse } from 'next/server'
import { AI_BUDGET_EXCEEDED_CODE, aiBudgetExceededMessage, extractUserAuthHeaders, termsConsentErrorResponse } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || process.env.NEXT_PUBLIC_BACKEND_URL || 'http://localhost:8080'

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

export async function POST(request: NextRequest) {
  try {
    const body: unknown = await request.json()
    if (!isRecord(body) || typeof body.company_name !== 'string' || typeof body.position !== 'undefined' && typeof body.position !== 'string') {
      return NextResponse.json({ error: '企業名または職種が不正です' }, { status: 400 })
    }
    if (!body.company_name.trim()) {
      return NextResponse.json({ error: '企業名を入力してください' }, { status: 400 })
    }

    const companyName = body.company_name.trim()
    const response = await fetch(`${BACKEND_URL.replace(/\/$/, '')}/api/companies/interview-hints`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...extractUserAuthHeaders(request) },
      body: JSON.stringify({
        company_name: companyName,
        position: body.position || '',
      }),
      signal: AbortSignal.timeout(30000),
    })

    if (!response.ok) {
      let errorMessage = '企業の面接傾向を取得できませんでした'
      try {
        const data: unknown = await response.json()
        const termsError = termsConsentErrorResponse(response.status, data)
        if (termsError) return termsError
        const budgetMessage = aiBudgetExceededMessage(data)
        if (budgetMessage) {
          return NextResponse.json(
            { error: budgetMessage, code: AI_BUDGET_EXCEEDED_CODE },
            { status: response.status },
          )
        }
        if (isRecord(data) && typeof data.error === 'string' && data.error.trim()) {
          errorMessage = data.error
        }
      } catch {
        // ignore
      }
      return NextResponse.json(
        { error: errorMessage },
        { status: response.status >= 500 ? 502 : response.status },
      )
    }

    const data: unknown = await response.json()
    if (
      !isRecord(data)
      || !Array.isArray(data.style_tags)
      || !data.style_tags.every((tag) => typeof tag === 'string')
      || !Array.isArray(data.top_questions)
      || !data.top_questions.every((question) => typeof question === 'string')
    ) {
      return NextResponse.json(
        { error: '企業の面接傾向を正しく読み取れませんでした' },
        { status: 502 },
      )
    }
    return NextResponse.json({
      style_tags: data.style_tags,
      top_questions: data.top_questions,
      company_brief: typeof data.company_brief === 'string' ? data.company_brief : '',
    })
  } catch (error: unknown) {
    const err = error as { cause?: { code?: string } }
    if (err?.cause?.code !== 'ECONNREFUSED') {
      console.error('[API] Interview hints error:', error)
    }
    return NextResponse.json(
      { error: '企業の面接傾向を取得できませんでした' },
      { status: 502 },
    )
  }
}
