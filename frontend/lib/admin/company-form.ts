/** 企業管理フォームの共通ロジック */

import { infoPayloadPatch, type InfoPayloadPatch } from './company-info-form'

export const WORK_STYLE_OPTIONS = ['リモート', 'ハイブリッド', 'オフィス'] as const

export type CompanyInfoSetters = {
  setDescription: (v: string) => void
  setIndustry: (v: string) => void
  setLocation: (v: string) => void
  setWebsiteUrl: (v: string) => void
  setFoundedYear: (v: string) => void
  setEmployeeCount: (v: string) => void
  setMainBusiness: (v: string) => void
  setCulture: (v: string) => void
  setWorkStyle: (v: string) => void
  setTechStack: (v: string) => void
  setWelfareDetails: (v: string) => void
  setSourceType: (v: string) => void
  setSourceUrl: (v: string) => void
  setLastModelUsed: (v: string) => void
  setLastFetchConfidence: (v: string) => void
  setPromptVersion?: (v: string) => void
}

/**
 * AI取得結果やAPI応答のペイロードをフォームのstateに反映する。
 * 空文字列・ゼロ値のフィールドは上書きしない（プロンプトの版だけは空でも上書きする）。
 * どの項目をどう上書きするかは infoPayloadPatch に一本化してある（会社概要の画面は reducer で同じ決まりを使う。SOCAIAGENT-540）。
 */
export function applyInfoPayload(
  data: Record<string, unknown>,
  setters: CompanyInfoSetters,
) {
  const patch = infoPayloadPatch(data)
  const setterOf: Record<keyof InfoPayloadPatch, ((v: string) => void) | undefined> = {
    description: setters.setDescription,
    industry: setters.setIndustry,
    location: setters.setLocation,
    websiteUrl: setters.setWebsiteUrl,
    foundedYear: setters.setFoundedYear,
    employeeCount: setters.setEmployeeCount,
    mainBusiness: setters.setMainBusiness,
    culture: setters.setCulture,
    workStyle: setters.setWorkStyle,
    techStack: setters.setTechStack,
    welfareDetails: setters.setWelfareDetails,
    sourceType: setters.setSourceType,
    sourceUrl: setters.setSourceUrl,
    lastModelUsed: setters.setLastModelUsed,
    lastFetchConfidence: setters.setLastFetchConfidence,
    promptVersion: setters.setPromptVersion,
  }
  for (const [field, value] of Object.entries(patch) as [keyof InfoPayloadPatch, string][]) {
    setterOf[field]?.(value)
  }
}
