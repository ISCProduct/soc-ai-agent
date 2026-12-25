import { groupSlotsByDay, schedulingService, SchedulingError, slotDay, slotTimeRange } from '@/lib/scheduling'
import { jstDateAfter, jstDayEnd, jstDayStart } from '@/lib/company/scheduling'

jest.mock('@/lib/auth', () => ({ authService: { getUserFetchHeaders: () => ({ 'X-User-Token': 't' }) } }))
jest.mock('@/lib/company/auth', () => ({ companyAuthService: { getAuthHeaders: () => ({ 'X-Company-User-Token': 'c' }) } }))

// SOCAIAGENT-923: 面接の日程調整
describe('候補日時の表示', () => {
  const slots = [
    { id: 1, start_at: '2027-01-04T00:00:00Z', end_at: '2027-01-04T01:00:00Z' },
    { id: 2, start_at: '2027-01-04T03:30:00Z', end_at: '2027-01-04T04:30:00Z' },
    { id: 3, start_at: '2027-01-05T00:00:00Z', end_at: '2027-01-05T01:00:00Z' },
  ]

  it('日本時間で日付と時間を出す', () => {
    expect(slotDay(slots[0].start_at)).toBe('1/4（月）')
    expect(slotTimeRange(slots[1])).toBe('12:30〜13:30')
  })

  it('日ごとにまとめる', () => {
    expect(groupSlotsByDay(slots).map((g) => [g.day, g.slots.map((s) => s.id)])).toEqual([
      ['1/4（月）', [1, 2]],
      ['1/5（火）', [3]],
    ])
  })
})

describe('期間の日付', () => {
  it('開始は日本時間の0時、終了は翌日の0時', () => {
    expect(jstDayStart('2027-01-04')).toBe('2027-01-04T00:00:00+09:00')
    expect(jstDayEnd('2027-01-04')).toBe('2027-01-04T15:00:00.000Z')
  })

  it('日本時間の日付で数える', () => {
    // UTC では 1/3 だが日本時間では 1/4 の朝
    expect(jstDateAfter(1, new Date('2027-01-03T23:00:00Z'))).toBe('2027-01-05')
  })
})

describe('schedulingService', () => {
  const realFetch = global.fetch
  afterEach(() => {
    global.fetch = realFetch
  })

  it('失敗の状態コードと文面を渡す', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 409,
      json: async () => ({ message: '選んだ日時は面接官の予定が入ったため選べなくなりました。' }),
    }) as unknown as typeof fetch
    const err = await schedulingService.choose('tok', 3).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(SchedulingError)
    expect((err as SchedulingError).status).toBe(409)
    expect((err as SchedulingError).message).toBe('選んだ日時は面接官の予定が入ったため選べなくなりました。')
    expect(global.fetch).toHaveBeenCalledWith('/api/scheduling/tok/confirm', expect.objectContaining({ method: 'POST', body: '{"slot_id":3}' }))
  })
})

describe('companySchedulingService.saveHours', () => {
  const realFetch = global.fetch
  afterEach(() => {
    global.fetch = realFetch
  })

  it('企業ポータルのプロキシが通す PATCH で送る', async () => {
    const hours = { weekdays: [1], start: '09:00', end: '18:00', time_zone: 'Asia/Tokyo' }
    global.fetch = jest.fn().mockResolvedValue({ ok: true, status: 200, json: async () => hours }) as unknown as typeof fetch
    const { companySchedulingService } = await import('@/lib/company/scheduling')
    await companySchedulingService.saveHours(hours)
    expect(global.fetch).toHaveBeenCalledWith('/api/company-portal/scheduling/hours', expect.objectContaining({ method: 'PATCH' }))
  })
})
