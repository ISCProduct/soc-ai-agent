import {
  RESULT_DISCLOSE_MAX_DAYS,
  canRejectStage,
  defaultResultDiscloseAt,
  isResultUndisclosed,
  maxResultDiscloseAt,
  resultDiscloseError,
  isAllowedMeetingUrl,
  isOpenApplicationStatus,
  nextSelectionStage,
  toSelectionStage,
  type MeetingProvider,
  type SelectionStage,
} from '@/lib/selection-interview'

// 本選考の選考ステップ（SOCAIAGENT-911）。Backend の selection_stage.go と同じ規則であること。
describe('選考ステップの遷移', () => {
  it.each<[SelectionStage, SelectionStage | null, boolean]>([
    ['screening', 'first', true],
    ['first', 'second', true],
    ['second', 'final', true],
    ['final', 'offer', true],
    ['offer', null, false],
    ['rejected', null, false],
  ])('%s の次は %s・不合格にできるか %s', (stage, next, reject) => {
    expect(nextSelectionStage(stage)).toBe(next)
    expect(canRejectStage(stage)).toBe(reject)
  })

  it('未設定・未知の値は書類として扱う', () => {
    expect(toSelectionStage(undefined)).toBe('screening')
    expect(toSelectionStage('interview')).toBe('screening')
    expect(toSelectionStage('final')).toBe('final')
  })
})

describe('面接リンクの検証', () => {
  it.each<[MeetingProvider, string, boolean]>([
    ['zoom', 'https://zoom.us/j/1', true],
    ['zoom', 'https://us02web.zoom.us/j/1?pwd=x', true],
    ['meet', 'https://meet.google.com/abc-defg-hij', true],
    ['meet', 'https://zoom.us/j/1', false],
    ['zoom', 'https://zoom.us.example.com/j/1', false],
    ['zoom', 'https://evilzoom.us/j/1', false],
    ['zoom', 'https://zoom.us@example.com/j/1', false],
    ['zoom', 'http://zoom.us/j/1', false],
    ['zoom', 'javascript:alert(1)', false],
    ['zoom', 'https://zoom.us:8443/j/1', false],
    ['zoom', 'https://zoom.us', false],
    ['meet', 'https://x.meet.google.com/abc', false],
    ['zoom', '', false],
    ['zoom', 'https://user@zoom.us/j/1', false],
    ['zoom', 'https://ZOOM.US/j/1', true],
    ['zoom', 'https://zoom.us/my/sample.room', true],
    ['zoom', 'https://zoom.us/s/1', false],
    ['meet', 'https://meet.google.com/linkredirect?dest=https://example.com/', false],
    ['zoom', 'https://zoom.us/j/' + '1'.repeat(600), false],
  ])('%s %s → %s', (provider, url, want) => {
    expect(isAllowedMeetingUrl(provider, url)).toBe(want)
  })
})

describe('選考が進行中か', () => {
  it.each([
    ['applied', true],
    ['interview_scheduled', true],
    ['interview', true],
    ['offered', true],
    ['not_applied', false],
    ['withdrawn', false],
    ['declined', false],
    ['rejected', false],
    ['accepted', false],
  ])('%s → %s', (status, want) => {
    expect(isOpenApplicationStatus(status)).toBe(want)
  })
})

// 不合格の結果の公開日時（SOCAIAGENT-911）。Backend の resultDisclosure と同じ範囲であること。
describe('不合格の公開日時', () => {
  const now = new Date(2027, 0, 10, 15, 30)
  const local = (d: Date) => {
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
  }

  it('既定は翌日の10時、上限は14日後', () => {
    expect(defaultResultDiscloseAt(now)).toBe('2027-01-11T10:00')
    expect(defaultResultDiscloseAt(new Date(2027, 0, 31, 23, 59))).toBe('2027-02-01T10:00')
    expect(maxResultDiscloseAt(now)).toBe('2027-01-24T15:30')
    expect(RESULT_DISCLOSE_MAX_DAYS).toBe(14)
  })

  it.each<[string, number, string | null]>([
    ['今', 0, null],
    ['5分前（時計のずれ）', -5, null],
    ['6分前', -6, '過去の日時は指定できません'],
    ['14日後', 14 * 24 * 60, null],
    ['14日と1分後', 14 * 24 * 60 + 1, '公開日時は14日以内にしてください'],
  ])('%s', (_, minutes, want) => {
    expect(resultDiscloseError(local(new Date(now.getTime() + minutes * 60 * 1000)), now)).toBe(want)
  })

  it('空や壊れた値は入力を促す', () => {
    expect(resultDiscloseError('', now)).toBe('公開日時を入力してください')
    expect(resultDiscloseError('x', now)).toBe('公開日時を入力してください')
  })

  it('公開日時がまだ来ていないか', () => {
    expect(isResultUndisclosed(new Date(now.getTime() + 1000).toISOString(), now)).toBe(true)
    expect(isResultUndisclosed(now.toISOString(), now)).toBe(false)
    expect(isResultUndisclosed(undefined, now)).toBe(false)
    expect(isResultUndisclosed('x', now)).toBe(false)
  })
})
