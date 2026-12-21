/**
 * @jest-environment jsdom
 */
import type { CapitalRelation } from '@/lib/company/data'
import type { CategoryScores } from '@/app/results/types'
import {
  buildEmptyRecommendationsMessage,
  emptyRecommendationsAction,
  buildEsRewriteQuery,
  buildInterviewQuery,
  collectRelatedCompanyIds,
  industryLabel,
  locationLabel,
  getTopCategoryScores,
  mapAnalysisScores,
  mapRecommendationToCompany,
  parseAnalysisResponse,
  resolveCompanyNameFromRelations,
} from '@/app/results/utils'

describe('mapRecommendationToCompany', () => {
  it('業種・所在地が無い企業を、既定値で埋めない（希望の条件を満たすように見せない）', () => {
    const company = mapRecommendationToCompany({ id: 1, category_name: 'A社' }, 0)
    expect(company.industry).toBe('')
    expect(company.location).toBe('')
    expect(industryLabel(company)).toBe('業種の情報なし')
    expect(locationLabel(company)).toBe('所在地の情報なし')
    expect(new URLSearchParams(buildInterviewQuery(company)).has('industry')).toBe(false)
    const known = mapRecommendationToCompany({ id: 2, category_name: 'B社', industry: '製造業', location: '愛知県' }, 1)
    expect(industryLabel(known)).toBe('製造業')
    expect(locationLabel(known)).toBe('愛知県')
  })

  it('「合う／合わない」は、知っている値だけを持つ', () => {
    expect(mapRecommendationToCompany({ id: 1, category_name: 'A社', feedback: 'fit' }, 0).feedback).toBe('fit')
    expect(mapRecommendationToCompany({ id: 1, category_name: 'A社', feedback: 'unfit' }, 0).feedback).toBe('unfit')
    expect(mapRecommendationToCompany({ id: 1, category_name: 'A社', feedback: 'x' }, 0).feedback).toBeUndefined()
    expect(mapRecommendationToCompany({ id: 1, category_name: 'A社' }, 0).feedback).toBeUndefined()
  })

  it('参考の印と理由（SOCAIAGENT-670）を、あればそのまま持つ。無ければ参考ではない', () => {
    const ref = mapRecommendationToCompany(
      { id: 1, category_name: 'A社', score: 60, is_reference: true, fit_note: '参考: 技術志向・安定志向で、あなたの傾向と企業の重視点が大きく離れています。' },
      0,
    )
    expect(ref.isReference).toBe(true)
    expect(ref.fitNote).toContain('参考: 技術志向')
    const hiring = mapRecommendationToCompany({ id: 3, category_name: 'C社', score: 70, job_matched: true }, 2)
    expect(hiring.jobMatched).toBe(true)
    const normal = mapRecommendationToCompany({ id: 2, category_name: 'B社', score: 80 }, 1)
    expect(normal.isReference).toBe(false)
    expect(normal.fitNote).toBeUndefined()
  })

  it('API フィールドを画面用 Company にマッピングする', () => {
    const company = mapRecommendationToCompany(
      {
        id: 10,
        match_id: 99,
        category_name: '株式会社テスト',
        industry: 'SIer',
        location: '大阪',
        employees: '100-500',
        reason: 'マッチ理由',
        score: 87,
        tags: ['成長'],
        tech_stack: ['Go'],
        category_scores: { technical: 80 },
        is_favorited: true,
        is_applied: true,
        application_id: 5,
      },
      0,
    )

    expect(company).toEqual({
      id: '10',
      matchId: 99,
      name: '株式会社テスト',
      industry: 'SIer',
      location: '大阪',
      employees: '100-500',
      description: 'マッチ理由',
      matchScore: 87,
      isReference: false,
      fitNote: undefined,
      jobMatched: false,
      feedback: undefined,
      tags: ['成長'],
      techStack: ['Go'],
      categoryScores: expect.objectContaining({ technical: 80, teamwork: 0 }),
      isFavorited: true,
      isApplied: true,
      applicationId: 5,
    })
  })

  it('部分的な category_scores を 0 埋めする', () => {
    const company = mapRecommendationToCompany({ category_scores: { technical: 80 } }, 0)
    expect(company.categoryScores?.technical).toBe(80)
    expect(company.categoryScores?.teamwork).toBe(0)
    expect(company.categoryScores?.communication).toBe(0)
  })

  it('職種名があるときだけ jobTitle を載せる', () => {
    expect(mapRecommendationToCompany({ job_title: '生産管理' }, 0).jobTitle).toBe('生産管理')
    expect(mapRecommendationToCompany({}, 0).jobTitle).toBeUndefined()
  })

  it('欠落フィールドにフォールバックを適用する', () => {
    const company = mapRecommendationToCompany({}, 2)

    expect(company.id).toBe('3')
    expect(company.name).toBe('企業 3')
    // 業種・所在地は既定値で埋めない（表示側で「情報なし」にする）
    expect(company.industry).toBe('')
    expect(company.location).toBe('')
    expect(company.employees).toBe('未定')
    expect(company.description).toBe('詳細情報は準備中です')
    expect(company.matchScore).toBe(0)
    expect(company.tags).toEqual([])
    expect(company.techStack).toEqual([])
    expect(company.isFavorited).toBe(false)
    expect(company.isApplied).toBe(false)
  })

  it('ID が大文字の場合も解決する', () => {
    expect(mapRecommendationToCompany({ ID: 42, name: 'A' }, 0).id).toBe('42')
  })

  it('企業ID・企業名の優先順位と、根拠軸数の 0 を維持する', () => {
    expect(mapRecommendationToCompany({
      id: '12', ID: 42, category_name: 'A社', name: '旧名', matched_axis_count: 0,
    }, 0)).toMatchObject({ id: '12', name: 'A社', matchedAxisCount: 0 })
  })
})

describe('buildEmptyRecommendationsMessage', () => {
  // #2220: 「データがありません」だけでは何が無いのか分からない。なぜか・次にすることを言う
  it('デフォルトメッセージは、計算待ちであることと次にすることを言う', () => {
    const message = buildEmptyRecommendationsMessage()
    expect(message).not.toContain('データがありません')
    expect(message).toContain('読み込み直して')
    expect(message).toContain('診断チャットを続けて')
  })

  it('insufficient_user_scores の場合は根拠不足メッセージ', () => {
    expect(buildEmptyRecommendationsMessage('insufficient_user_scores')).toContain('回答の根拠が足りません')
  })

  it('insufficient_company_data の場合は企業データ不足メッセージ', () => {
    expect(buildEmptyRecommendationsMessage('insufficient_company_data')).toContain('公開済みの企業データがありません')
  })

  // #1380: 企業は公開済みでプロファイルだけが無い状態。
  // 「企業情報を公開するまで」と案内すると、公開作業では直らない問題に
  // 誤った復旧手順を見せることになる。
  it('insufficient_company_profiles は公開を促さずプロファイル生成を案内する', () => {
    const message = buildEmptyRecommendationsMessage('insufficient_company_profiles')
    expect(message).toContain('プロファイル')
    expect(message).not.toContain('公開済みの企業データがありません')
  })

  it('diagnostics が渡されてもユーザー向けメッセージに内部指標を含めない', () => {
    const message = buildEmptyRecommendationsMessage('matching_results_empty', {
      user_score_count: 1,
      active_company_count: 2,
      weight_profile_count: 3,
    })
    expect(message).not.toContain('スコア数')
    expect(message).not.toContain('企業数')
    expect(message).not.toContain('プロファイル数')
    expect(message).not.toContain('undefined')
  })
})

describe('emptyRecommendationsAction', () => {
  it('根拠が足りないときは診断チャットを続ける、それ以外は読み込み直す', () => {
    expect(emptyRecommendationsAction('insufficient_user_scores')).toBe('chat')
    expect(emptyRecommendationsAction('insufficient_company_data')).toBe('reload')
    expect(emptyRecommendationsAction('insufficient_company_profiles')).toBe('reload')
    expect(emptyRecommendationsAction('matching_results_empty')).toBe('reload')
    expect(emptyRecommendationsAction()).toBe('reload')
  })
})

describe('getTopCategoryScores', () => {
  const scores: CategoryScores = {
    technical: 10,
    teamwork: 90,
    leadership: 50,
    creativity: 20,
    stability: 30,
    growth: 80,
    work_life: 40,
    challenge: 70,
    detail: 5,
    communication: 60,
  }

  it('スコア降順で上位 N 件を返す', () => {
    expect(getTopCategoryScores(scores, 3)).toEqual([
      { label: 'チームワーク', score: 90 },
      { label: '成長意欲', score: 80 },
      { label: '挑戦意欲', score: 70 },
    ])
  })

  it('limit 省略時は 3 件', () => {
    expect(getTopCategoryScores(scores)).toHaveLength(3)
  })
})

describe('mapAnalysisScores', () => {
  it('0-1 スコアを百分率に丸める', () => {
    expect(mapAnalysisScores({
      job_score: 0.856,
      interest_score: 0.5,
      aptitude_score: 0,
      future_score: 1,
    })).toEqual({
      job: 86,
      interest: 50,
      aptitude: 0,
      future: 100,
    })
  })

  it('旧形式の数値文字列を変換し、欠けたスコアを 0 にする', () => {
    expect(mapAnalysisScores({ job_score: '0.5' })).toEqual({ job: 50, interest: 0, aptitude: 0, future: 0 })
  })
})

describe('parseAnalysisResponse', () => {
  it('有効な職種候補とコメントだけを残し、壊れたスコアを 0 にする', () => {
    expect(parseAnalysisResponse({
      job_suitability_comment: ['不正なコメント'],
      score_comment: '分析コメント',
      scores: { job_score: 0.5, interest_score: {} },
      suggested_roles: [null, { title: '開発職', reason: '希望と一致' }, { title: '営業職' }],
    })).toEqual({
      jobSuitabilityComment: '',
      scoreComment: '分析コメント',
      scores: { job: 50, interest: 0, aptitude: 0, future: 0 },
      suggestedRoles: [{ title: '開発職', reason: '希望と一致' }],
    })
  })
})

describe('buildInterviewQuery', () => {
  it('面接ページ用クエリを組み立てる', () => {
    expect(buildInterviewQuery({
      id: '7',
      name: 'テスト株式会社',
      industry: 'IT',
    })).toBe('company_id=7&company_name=%E3%83%86%E3%82%B9%E3%83%88%E6%A0%AA%E5%BC%8F%E4%BC%9A%E7%A4%BE&industry=IT')
  })
})

describe('buildEsRewriteQuery', () => {
  it('ES添削・リライトページ用に企業名だけをクエリ化する', () => {
    expect(buildEsRewriteQuery({ name: 'テスト株式会社' })).toBe(
      'company_name=%E3%83%86%E3%82%B9%E3%83%88%E6%A0%AA%E5%BC%8F%E4%BC%9A%E7%A4%BE',
    )
  })
})

describe('collectRelatedCompanyIds / resolveCompanyNameFromRelations', () => {
  const relations: CapitalRelation[] = [
    {
      id: 1,
      parent_id: 10,
      child_id: 20,
      relation_type: 'capital_subsidiary',
      description: '',
      parent: { id: 10, name: '親会社' },
      child: { id: 20, name: '子会社' },
    },
    {
      id: 2,
      from_id: 10,
      to_id: 30,
      relation_type: 'business_partner',
      description: '提携',
      from: { id: 10, name: '親会社' },
      to: { id: 30, name: '取引先' },
    },
  ]

  it('資本関係の関連 ID を収集する', () => {
    expect(Array.from(collectRelatedCompanyIds(10, 'capital', relations)).sort()).toEqual([10, 20])
  })

  it('ビジネス関係の関連 ID を収集する', () => {
    expect(Array.from(collectRelatedCompanyIds(10, 'business', relations)).sort()).toEqual([10, 30])
  })

  it('関係データから企業名を解決する', () => {
    expect(resolveCompanyNameFromRelations(20, relations)).toBe('子会社')
    expect(resolveCompanyNameFromRelations(999, relations)).toBe('企業 999')
  })
})
