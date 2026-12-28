import { historyReportState, HISTORY_REPORT_STALE_MS } from '@/app/interview/historyReport'

const ended = '2026-12-28T00:00:00Z'
const endedMs = Date.parse(ended)

describe('historyReportState', () => {
  it.each([
    ['未開始', { status: 'pending', ended_at: ended }, false, 'not_finished'],
    ['進行中', { status: 'in_progress', ended_at: ended }, false, 'not_finished'],
  ] as const)('%s は not_finished', (_name, session, hasReport, want) => {
    expect(historyReportState(session, hasReport, endedMs + HISTORY_REPORT_STALE_MS)).toBe(want)
  })

  it('レポートがあれば ready', () => {
    expect(historyReportState({ status: 'finished', ended_at: ended }, true, endedMs + HISTORY_REPORT_STALE_MS)).toBe('ready')
  })

  it('終了から10分未満でレポートが無ければ generating', () => {
    expect(historyReportState({ status: 'finished', ended_at: ended }, false, endedMs + HISTORY_REPORT_STALE_MS - 1)).toBe('generating')
  })

  it('終了から10分以上でレポートが無ければ failed', () => {
    expect(historyReportState({ status: 'finished', ended_at: ended }, false, endedMs + HISTORY_REPORT_STALE_MS)).toBe('failed')
  })

  it.each([
    ['ended_at が無い', { status: 'finished' }],
    ['ended_at が壊れている', { status: 'finished', ended_at: 'not-a-date' }],
  ] as const)('%s 完了面接は failed', (_name, session) => {
    expect(historyReportState(session, false, endedMs)).toBe('failed')
  })

  it('report_stage が failed なら時間内でも failed', () => {
    expect(historyReportState(
      { status: 'finished', ended_at: ended, report_stage: 'failed' },
      false,
      endedMs + 60_000,
    )).toBe('failed')
  })

  it('再投入後は起点から10分未満なら generating、10分以上なら failed', () => {
    const session = { status: 'finished', ended_at: ended }
    const retryAt = endedMs + HISTORY_REPORT_STALE_MS + 60_000
    expect(historyReportState(session, false, retryAt + HISTORY_REPORT_STALE_MS - 1, retryAt)).toBe('generating')
    expect(historyReportState(session, false, retryAt + HISTORY_REPORT_STALE_MS, retryAt)).toBe('failed')
  })

  it('再投入後に report_stage が failed なら10分待たず failed', () => {
    const retryAt = endedMs + HISTORY_REPORT_STALE_MS + 60_000
    expect(historyReportState(
      { status: 'finished', ended_at: ended, report_stage: 'failed' },
      false,
      retryAt + 60_000,
      retryAt,
    )).toBe('failed')
  })

  it('再投入直後に以前の failed が残っていても、段階が進むまでは generating', () => {
    const retryAt = endedMs + HISTORY_REPORT_STALE_MS + 60_000
    expect(historyReportState(
      { status: 'finished', ended_at: ended, report_stage: 'failed' },
      false,
      retryAt + 60_000,
      retryAt,
      true,
    )).toBe('generating')
  })
})
