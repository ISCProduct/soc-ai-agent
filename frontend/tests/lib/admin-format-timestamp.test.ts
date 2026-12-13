import { formatAdminTimestamp } from '@/lib/admin/format-timestamp'

// 期待値は JST の固定文字列。npm test は TZ=Asia/Tokyo で動く。
// Z を外すと 2026/11/30 5:12:33 になり、UTC のランナーでも落ちる。
describe('formatAdminTimestamp', () => {
  it('タイムゾーン表記の無い日時は UTC として読む', () => {
    expect(formatAdminTimestamp('2026-11-30 05:12:33')).toBe('2026/11/30 14:12:33')
    expect(formatAdminTimestamp('2026-11-30 05:12:33')).not.toBe('2026/11/30 5:12:33')
  })

  it('RFC3339 はそのまま日時として読む', () => {
    const raw = '2026-11-30T05:12:33.123456Z'
    expect(formatAdminTimestamp(raw)).toBe('2026/11/30 14:12:33')
    expect(formatAdminTimestamp(raw)).not.toContain('T')
  })

  it('空は - を出し、解釈できない文字列はそのまま出す', () => {
    expect(formatAdminTimestamp('')).toBe('-')
    expect(formatAdminTimestamp('   ')).toBe('-')
    expect(formatAdminTimestamp(null)).toBe('-')
    expect(formatAdminTimestamp(undefined)).toBe('-')
    expect(formatAdminTimestamp('foo')).toBe('foo')
    expect(formatAdminTimestamp('foo')).not.toBe('Invalid Date')
  })
})
