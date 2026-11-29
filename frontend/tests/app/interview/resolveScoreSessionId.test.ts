/**
 * @jest-environment jsdom
 */
/**
 * 面接前後のスコア比較に使うセッションID（SOCAIAGENT-744）。
 * チャットのセッションIDは sessionStorage の chatSessionId にある（localStorage の chat_session_id は誰も書かない）。
 */
import { resolveScoreSessionId } from '@/app/interview/hooks/useInterviewReport'

describe('resolveScoreSessionId', () => {
  beforeEach(() => {
    sessionStorage.clear()
    localStorage.clear()
  })

  it('sessionStorage の chatSessionId があればそれを使う', () => {
    sessionStorage.setItem('chatSessionId', 'sess-1')
    expect(resolveScoreSessionId(7)).toBe('sess-1')
  })

  it('チャットセッションが無ければ interview-{userId}', () => {
    expect(resolveScoreSessionId(7)).toBe('interview-7')
  })
})
