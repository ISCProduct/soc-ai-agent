import {
  canRejectStage,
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
