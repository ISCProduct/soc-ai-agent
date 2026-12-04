import { formatDateTime } from '@/lib/i18n/format'
import { formatAdminTimestamp } from '@/lib/admin/format-timestamp'

describe('formatAdminTimestamp', () => {
  it('タイムゾーン表記の無い日時は UTC として読む', () => {
    const expected = formatDateTime(new Date('2026-11-30T05:12:33Z'))
    expect(formatAdminTimestamp('2026-11-30 05:12:33')).toBe(expected)
    expect(formatAdminTimestamp('2026-11-30 05:12:33')).not.toBe('2026-11-30 05:12:33')
  })

  it('RFC3339 はそのまま日時として読む', () => {
    const raw = '2026-11-30T05:12:33.123456Z'
    expect(formatAdminTimestamp(raw)).toBe(formatDateTime(new Date(raw)))
    expect(formatAdminTimestamp(raw)).not.toContain('T')
  })

  it('空は - を出し、解釈できない文字列はそのまま出す', () => {
    expect(formatAdminTimestamp('')).toBe('-')
    expect(formatAdminTimestamp(null)).toBe('-')
    expect(formatAdminTimestamp(undefined)).toBe('-')
    expect(formatAdminTimestamp('foo')).toBe('foo')
    expect(formatAdminTimestamp('foo')).not.toBe('Invalid Date')
  })
})
