/**
 * 学生に見せる面接の記録の呼び名と、推移グラフの横軸（SOCAIAGENT-1017）。
 * 内部の ID は出さず、企業名・職種と日付で見分ける。
 */
import { interviewComparisonLabels, interviewSessionTitle, interviewTrendAxisLabels } from '@/lib/interview'

describe('interviewSessionTitle', () => {
  it('企業名と職種がそろっていれば両方を出す', () => {
    expect(interviewSessionTitle({ company_name: 'A社', position: 'エンジニア' })).toBe('A社・エンジニアの練習')
  })

  it('片方だけならその片方を出す', () => {
    expect(interviewSessionTitle({ company_name: 'A社', position: '' })).toBe('A社の練習')
    expect(interviewSessionTitle({ position: 'デザイナー' })).toBe('デザイナーの練習')
  })

  it('どちらも無い・空白だけなら「面接練習」', () => {
    expect(interviewSessionTitle({})).toBe('面接練習')
    expect(interviewSessionTitle({ company_name: '  ', position: '' })).toBe('面接練習')
  })

  it('前後の空白は落とす', () => {
    expect(interviewSessionTitle({ company_name: ' A社 ', position: ' 営業 ' })).toBe('A社・営業の練習')
  })
})

describe('interviewTrendAxisLabels', () => {
  it('日が違えば日本時間の月/日だけを出す', () => {
    expect(interviewTrendAxisLabels([
      { created_at: '2026-11-01T01:00:00Z' },
      { created_at: '2026-11-10T01:00:00Z' },
    ])).toEqual(['11/1', '11/10'])
  })

  it('日付は日本時間で数える（UTC では前日の夜）', () => {
    expect(interviewTrendAxisLabels([{ created_at: '2026-11-01T15:30:00Z' }])).toEqual(['11/2'])
  })

  it('同じ日の練習が複数あれば時刻も付ける。ほかの日は日付だけ', () => {
    expect(interviewTrendAxisLabels([
      { created_at: '2026-11-01T01:00:00Z' },
      { created_at: '2026-11-01T05:30:00Z' },
      { created_at: '2026-11-03T01:00:00Z' },
    ])).toEqual(['11/1 10:00', '11/1 14:30', '11/3'])
  })

  it('日時が読めない点は「—」で、ほかの点の数え方に混ぜない', () => {
    expect(interviewTrendAxisLabels([
      { created_at: '' },
      { created_at: 'not-a-date' },
      { created_at: '2026-11-01T01:00:00Z' },
    ])).toEqual(['—', '—', '11/1'])
  })

  it('年をまたぐ履歴は年も付け、同じ月日でも見分けられる', () => {
    const labels = interviewTrendAxisLabels([
      { created_at: '2025-12-22T01:00:00Z' },
      { created_at: '2026-12-22T01:00:00Z' },
    ])
    expect(labels[0]).toContain('2025')
    expect(labels[1]).toContain('2026')
    expect(labels[0]).not.toEqual(labels[1])
  })

  it('ID のような # は出さない', () => {
    const labels = interviewTrendAxisLabels([{ created_at: '2026-11-01T01:00:00Z' }])
    expect(labels.join('')).not.toContain('#')
  })
})

describe('interviewComparisonLabels', () => {
  it('分が違えば日本時間の日時（分まで）だけを出す', () => {
    const labels = interviewComparisonLabels([
      { created_at: '2026-11-01T01:00:00Z' },
      { created_at: '2026-11-01T01:05:00Z' },
    ])
    expect(labels[0]).toContain('10:00')
    expect(labels[1]).toContain('10:05')
    expect(labels[0]).not.toMatch(/10:00:\d\d/)
  })

  it('同じ分に終わった回は秒まで出して見分ける。ほかの回は分まで', () => {
    const labels = interviewComparisonLabels([
      { created_at: '2026-11-01T01:00:10Z' },
      { created_at: '2026-11-01T01:00:40Z' },
      { created_at: '2026-11-02T01:00:00Z' },
    ])
    expect(labels[0]).toContain('10:00:10')
    expect(labels[1]).toContain('10:00:40')
    expect(labels[2]).not.toMatch(/10:00:\d\d/)
  })

  it('秒まで同じなら、古い順に「（n 回目）」を足す', () => {
    const labels = interviewComparisonLabels([
      { created_at: '2026-11-01T01:00:10Z' },
      { created_at: '2026-11-01T01:00:10Z' },
    ])
    expect(labels[0]).toMatch(/10:00:10（1 回目）$/)
    expect(labels[1]).toMatch(/10:00:10（2 回目）$/)
  })

  it('日時が読めない回は「日時不明」で、2 件あれば回目で見分ける', () => {
    expect(interviewComparisonLabels([{ created_at: '' }])).toEqual(['日時不明'])
    expect(interviewComparisonLabels([{ created_at: '' }, { created_at: 'x' }])).toEqual(['日時不明（1 回目）', '日時不明（2 回目）'])
  })

  it('ID のような # は出さない', () => {
    expect(interviewComparisonLabels([{ created_at: '2026-11-01T01:00:00Z' }]).join('')).not.toContain('#')
  })
})
