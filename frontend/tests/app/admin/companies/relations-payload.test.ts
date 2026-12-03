import { formatFetchedAt, parseRelationsPayload } from '@/app/admin/companies/[id]/relations/types'

// SOCAIAGENT-552: 関係情報の API の応答を、画面の状態に直す処理（page-content から分けたもの）
describe('parseRelationsPayload', () => {
  it('関係は、種類の既定を取引先にし、曖昧な社名を外す', () => {
    const patch = parseRelationsPayload({
      relations: [
        { name: '山田工業株式会社', relation_type: 'capital_subsidiary', ratio: 51, description: '出資比率51%で開発を委託' },
        { name: '鈴木商事株式会社' },
        { name: '不明', relation_type: 'business_partner' },
        { name: '' },
      ],
    })
    expect(patch.relations).toEqual([
      { name: '山田工業株式会社', relation_type: 'capital_subsidiary', ratio: 51, description: '出資比率51%で開発を委託' },
      { name: '鈴木商事株式会社', relation_type: 'business_partner', ratio: undefined, description: '' },
    ])
  })

  it('市場情報は、欠けた項目を既定（非上場・空の証券コード）で埋める', () => {
    expect(parseRelationsPayload({ market_info: { is_listed: 1 } }).marketInfo).toEqual({ is_listed: true, market_type: 'unlisted', stock_code: '' })
  })

  it('応答に無い項目・空の文字列は、今の値を変えない（undefined のまま）', () => {
    expect(parseRelationsPayload({ relations: 'x', source: '', model_used: 3, confidence: null })).toEqual({})
    expect(parseRelationsPayload({ source: 'gbiz', model_used: 'gpt-4o', confidence: 'high' })).toEqual({ source: 'gbiz', modelUsed: 'gpt-4o', confidence: 'high' })
  })
})

describe('formatFetchedAt', () => {
  it('未取得は「未取得」、日時として読めない値はそのまま出す', () => {
    expect(formatFetchedAt(null)).toBe('未取得')
    expect(formatFetchedAt('きのう')).toBe('きのう')
    expect(formatFetchedAt('2026-11-30T03:00:00Z')).toMatch(/2026/)
  })
})
