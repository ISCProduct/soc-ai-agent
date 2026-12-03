import { formatDateTime } from '@/lib/i18n/format'
import { sanitizeRelationDescription, isClearOrganizationName } from '@/lib/relation-labels'

export type RelationEntry = {
  name: string
  relation_type: string
  ratio?: number
  description?: string
}

export type MarketInfo = {
  is_listed: boolean
  market_type: string
  stock_code?: string
}

export const RELATION_LABELS: Record<string, string> = {
  capital_subsidiary: '子会社',
  capital_affiliate: '関連会社',
  business_partner: '取引先',
  business_procurement: '調達（gBiz）',
  business_subsidy: '補助金（gBiz）',
}

export const INITIAL_MARKET_INFO: MarketInfo = {
  is_listed: false,
  market_type: 'unlisted',
  stock_code: '',
}

/** 関係情報の API の応答のうち、画面に反映するもの。応答に無い項目は undefined（今の値を変えない） */
export type RelationsPayloadPatch = {
  relations?: RelationEntry[]
  marketInfo?: MarketInfo
  source?: string
  modelUsed?: string
  confidence?: string
}

/**
 * 関係情報の API（保存済み・取得・確定・強制再取得）の応答を、画面の状態に直す（SOCAIAGENT-552 で page-content から分けた）。
 * - 関係は、種別ラベル（主要取引先など）を説明欄から外し、曖昧な社名を除く
 * - 文字列の項目は、空でなければ反映する
 */
export function parseRelationsPayload(data: Record<string, unknown>): RelationsPayloadPatch {
  const patch: RelationsPayloadPatch = {}
  if (Array.isArray(data.relations)) {
    patch.relations = data.relations
      .map((r) => {
        const item = r as RelationEntry
        return {
          name: item.name || '',
          relation_type: item.relation_type || 'business_partner',
          ratio: item.ratio,
          // 種別ラベル（主要取引先など）は説明欄に入れない。取引内容だけ残す。
          description: sanitizeRelationDescription(item.description || ''),
        }
      })
      .filter((r) => isClearOrganizationName(r.name))
  }
  if (data.market_info && typeof data.market_info === 'object') {
    const m = data.market_info as MarketInfo
    patch.marketInfo = {
      is_listed: Boolean(m.is_listed),
      market_type: m.market_type || 'unlisted',
      stock_code: m.stock_code || '',
    }
  }
  if (typeof data.source === 'string' && data.source) patch.source = data.source
  if (typeof data.model_used === 'string' && data.model_used) patch.modelUsed = data.model_used
  if (typeof data.confidence === 'string' && data.confidence) patch.confidence = data.confidence
  return patch
}

/** 最終取得の日時の表示。未取得は「未取得」、日時として読めない値はそのまま出す */
export function formatFetchedAt(v: string | null): string {
  if (!v) return '未取得'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : formatDateTime(d)
}
