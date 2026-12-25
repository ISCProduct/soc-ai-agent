import type { FormatFinding } from '@/components/feedback/FormatFindingsSection'

/**
 * 履歴書レビューページ向けの共有型。
 */

export type ReviewItem = {
  id: number
  page_number: number
  severity: string
  message: string
  suggestion?: string
  /** 指摘が指している原文 */
  quote?: string
  /** quote をそのまま置き換えられる一文。AIの提案であり、確定した本文ではない */
  rewrite?: string
  /** low_ocr_confidence のとき、読み取りが不確かなので書き換え案を出していない */
  rewrite_withheld?: string
  /** 書類の上の位置。{"bbox":[x0,y0,x1,y1],"page_width":W,"page_height":H} のJSON文字列（画素。左上が原点） */
  bbox?: string
}

/** レビュー中に Backend が送る進み具合。percent は処理の節目ごとの目安 */
export type ReviewProgress = {
  /** 0=書類を読み取る / 1=内容を確認する / 2=レポートを書く / 3=仕上げをする */
  stage: number
  percent: number
}

/** 指摘より先に届くスコア・内訳・総評（SOCAIAGENT-1026）。最終結果と同じ値 */
export type EarlyScore = {
  score: number
  itemScoresJson?: string | null
  summary: string
}

export type ReviewResult = {
  review: {
    id: number
    /** 総合スコア(0-100)。採点できなかったときは null（#1529） */
    score: number | null
    /** 項目別スコア(0-5)のJSON文字列。内訳が無いレビューでは未設定 */
    item_scores_json?: string | null
    summary: string
  }
  items: ReviewItem[]
  annotated_available: boolean
  /** ルールによる形式チェックの指摘(#1530)。古い応答には無い */
  format_findings?: FormatFinding[]
}

export type CompanyCandidate = {
  name: string
  description?: string
  source: string
  exists?: boolean
  confidence?: string
  company_id?: number
  evidence_urls?: string[]
}

// 重要度の表示は形式チェック（#1530）と共通なので lib/severity.ts に置く
export type { SeverityChipColor, SeverityConfig } from '@/lib/severity'
