import {
  parseCompanyJobPositions,
  stageFromSchedule,
  toCompanyPosition,
} from '@/app/interview/interviewStage'

// SOCAIAGENT-853: 予定に次の面接があれば、その段階を初めから選んでおく。無ければ指定なし。
describe('stageFromSchedule', () => {
  // 判定はローカル日付の0時基準なので、境界のテストは実行環境の TZ に合わせてローカル時刻で組み立てる
  const local = (h: number, m: number, day = 12) => new Date(2026, 11, day, h, m)
  const now = local(9, 0)
  const ev = (company_name: string, stage: string, scheduled_at: string) => ({ company_name, stage, scheduled_at })

  it.each([
    ['1次面接', 'first'],
    ['2次面接', 'second'],
    ['最終面接', 'final'],
  ])('%s の予定は %s', (stage, want) => {
    expect(stageFromSchedule([ev('A社', stage, '2026-12-15T10:00:00+09:00')], 'A社', now)).toBe(want)
  })

  it('同じ会社の予定が複数あれば、いちばん近い未来の予定を使う', () => {
    const events = [
      ev('A社', '最終面接', '2026-12-30T10:00:00+09:00'),
      ev('A社', '2次面接', '2026-12-14T10:00:00+09:00'),
    ]
    expect(stageFromSchedule(events, 'A社', now)).toBe('second')
  })

  it('当日の面接は時刻が過ぎていても使う（今日の0時以降）。前日は使わない', () => {
    expect(stageFromSchedule([ev('A社', '最終面接', local(0, 0).toISOString())], 'A社', now)).toBe('final')
    expect(stageFromSchedule([ev('A社', '最終面接', local(23, 59, 11).toISOString())], 'A社', now)).toBe('')
  })

  it('過去の予定・別の会社・面接以外の段階は使わない', () => {
    const events = [
      ev('A社', '1次面接', '2026-12-01T10:00:00+09:00'),
      ev('B社', '最終面接', '2026-12-20T10:00:00+09:00'),
      ev('A社', '書類選考', '2026-12-20T10:00:00+09:00'),
      ev('A社', '内定', '2026-12-21T10:00:00+09:00'),
    ]
    expect(stageFromSchedule(events, 'A社', now)).toBe('')
  })

  it('会社名の前後の空白は無視する。形の崩れた予定は読み飛ばす', () => {
    const events: unknown[] = [null, { company_name: 1 }, ev(' A社 ', '2次面接', '2026-12-20T10:00:00+09:00')]
    expect(stageFromSchedule(events, 'A社', now)).toBe('second')
    expect(stageFromSchedule('not array', 'A社', now)).toBe('')
    expect(stageFromSchedule(events, '', now)).toBe('')
  })
})

describe('parseCompanyJobPositions', () => {
  it('positions の title を取り出し、空・重複は除く', () => {
    const raw = { positions: [{ id: 1, title: '組込みエンジニア' }, { id: 2, title: ' ' }, { id: 3, title: '組込みエンジニア' }, { id: 4, title: '営業' }, 'x'] }
    expect(parseCompanyJobPositions(raw)).toEqual([
      { id: 1, title: '組込みエンジニア' },
      { id: 4, title: '営業' },
    ])
  })

  it('形が違えば空（従来どおりの候補だけにする）', () => {
    expect(parseCompanyJobPositions(null)).toEqual([])
    expect(parseCompanyJobPositions({ positions: 'x' })).toEqual([])
  })
})

describe('toCompanyPosition', () => {
  it('企業の募集職種を面接の職種として扱える形にする', () => {
    const p = toCompanyPosition({ id: 7, title: '組込みエンジニア' }, 'sier')
    expect(p.id).toBe('job-7')
    expect(p.title).toBe('組込みエンジニア')
    expect(p.category).toBe('sier')
    expect(p.questions).toBeGreaterThan(0)
  })
})
