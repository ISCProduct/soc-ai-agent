/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import InterviewSummary from '@/app/interview/components/InterviewSummary'
import { interviewApi } from '@/lib/interview'
import type { InterviewDetail, InterviewReport, InterviewUtterance } from '@/lib/interview'

describe('InterviewSummary', () => {
  afterEach(() => {
    jest.restoreAllMocks()
  })

  // スコアが算出できなかったレポート（#795 でスコアだけ捨てる経路がある）。
  // 空オブジェクトは truthy なので、件数を見ないと 0/0 で「NaN / 5」と表示される。
  it.each([
    ['空オブジェクト', '{}'],
    ['空文字', ''],
    ['null', 'null'],
  ])('スコアが%sでも講評を表示し、NaN を出さない', (_name, scoresJson) => {
    const report: InterviewReport = {
      session_id: 1,
      summary_text: '落ち着いて回答できていました。',
      scores_json: scoresJson,
      evidence_json: '',
      strengths_json: JSON.stringify(['結論から話せる']),
      improvements_json: JSON.stringify(['数値を添える']),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }

    render(<InterviewSummary report={report} />)

    // 講評は届く
    expect(screen.getByText('落ち着いて回答できていました。')).toBeInTheDocument()
    // スコア欄は出さない
    expect(screen.queryByText('評価の内訳')).not.toBeInTheDocument()
    // NaN を画面に出さない
    expect(document.body.textContent).not.toMatch(/NaN/)
  })

  it('面接サマリーとスコア情報を表示する', () => {
    const report: InterviewReport = {
      session_id: 1,
      summary_text: '総合的に落ち着いて回答できています。',
      scores_json: JSON.stringify({
        logic: 4.5,
        communication: 4.0,
      }),
      evidence_json: JSON.stringify({
        logic: '結論から先に説明できていました。',
      }),
      strengths_json: JSON.stringify(['結論ファーストで回答できる']),
      improvements_json: JSON.stringify(['具体例を増やす']),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }

    render(<InterviewSummary report={report} />)

    expect(screen.getByText('総合評価')).toBeInTheDocument()
    expect(screen.getByText('総合的に落ち着いて回答できています。')).toBeInTheDocument()
    expect(screen.getByText('評価の内訳')).toBeInTheDocument()
    expect(screen.getByText('論理性')).toBeInTheDocument()
    expect(screen.getByText('4.5 / 5')).toBeInTheDocument()
    expect(screen.getByText('「結論から先に説明できていました。」')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '論理性の根拠発言を見る' })).not.toBeInTheDocument()
  })

  it('評点の引用から該当する発話ログを開く', () => {
    const report: InterviewReport = {
      session_id: 7,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '私は結論から説明しました。' }),
      evidence_utterance_ids_json: JSON.stringify({ logic: 42 }),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    const utterances: InterviewUtterance[] = [
      {
        id: 42,
        session_id: 7,
        role: 'user',
        text: '私は結論から説明しました。',
        created_at: '2026-01-01T00:00:00Z',
      },
    ]

    const onPlayEvidence = jest.fn()
    render(<InterviewSummary report={report} utterances={utterances} onPlayEvidence={onPlayEvidence} />)

    const evidenceButton = screen.getByRole('button', { name: '論理性の根拠発言を見る' })
    fireEvent.click(evidenceButton)

    const log = screen.getByRole('region', { name: '面接発話ログ' })
    expect(evidenceButton).toHaveAttribute('aria-controls', log.id)
    expect(evidenceButton).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('私は結論から説明しました。').closest('[aria-current="location"]')).toHaveFocus()

    fireEvent.click(screen.getByRole('button', { name: '論理性の根拠を録画で再生' }))
    expect(onPlayEvidence).toHaveBeenCalledWith(42)
  })

  it('発話IDがNULLの旧レポートには発言へのリンクを出さない', () => {
    const report: InterviewReport = {
      session_id: 7,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '私は結論から説明しました。' }),
      evidence_utterance_ids_json: null,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }

    render(<InterviewSummary report={report} utterances={[]} />)

    expect(screen.getByText('「私は結論から説明しました。」')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '論理性の根拠発言を見る' })).not.toBeInTheDocument()
  })

  it('発話ログが無く取得もできないときは発言へのリンクを出さない', () => {
    const report: InterviewReport = {
      session_id: 7,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '私は結論から説明しました。' }),
      evidence_utterance_ids_json: JSON.stringify({ logic: 42 }),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    const getDetail = jest.spyOn(interviewApi, 'getDetail')

    render(<InterviewSummary report={report} />)

    expect(screen.queryByRole('button', { name: '論理性の根拠発言を見る' })).not.toBeInTheDocument()
    expect(getDetail).not.toHaveBeenCalled()
  })

  it('発話IDが読み込んだログに無いときは見つからないことを伝える', () => {
    const report: InterviewReport = {
      session_id: 7,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '私は結論から説明しました。' }),
      evidence_utterance_ids_json: JSON.stringify({ logic: 99 }),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    const utterances: InterviewUtterance[] = [
      {
        id: 42,
        session_id: 7,
        role: 'user',
        text: '別の発話です。',
        created_at: '2026-01-01T00:00:00Z',
      },
    ]

    render(<InterviewSummary report={report} utterances={utterances} />)

    fireEvent.click(screen.getByRole('button', { name: '論理性の根拠発言を見る' }))

    expect(screen.getByText('該当発言が見つかりません。')).toBeInTheDocument()
    expect(screen.getByText('別の発話です。')).toBeInTheDocument()
  })

  it('ライブレポートでは必要になったときだけ発話ログを取得する', async () => {
    const report: InterviewReport = {
      session_id: 7,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '私は結論から説明しました。' }),
      evidence_utterance_ids_json: JSON.stringify({ logic: 42 }),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    const utterances: InterviewUtterance[] = [
      {
        id: 42,
        session_id: 7,
        role: 'user',
        text: '私は結論から説明しました。',
        created_at: '2026-01-01T00:00:00Z',
      },
    ]
    const detail: InterviewDetail = {
      session: {
        id: 7,
        user_id: 1,
        status: 'finished',
        language: 'ja',
        estimated_cost_usd: 0,
        template_version: '',
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
      utterances,
    }
    const getDetail = jest.spyOn(interviewApi, 'getDetail')
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce(detail)
    jest.spyOn(interviewApi, 'getPhraseSuggestions').mockResolvedValue([])

    render(<InterviewSummary report={report} userId={1} />)
    expect(getDetail).not.toHaveBeenCalled()

    const evidenceButton = screen.getByRole('button', { name: '論理性の根拠発言を見る' })
    fireEvent.click(evidenceButton)
    expect(evidenceButton).toBeDisabled()
    expect(evidenceButton).toHaveTextContent('発言を読み込み中...')
    expect(await screen.findByRole('alert')).toHaveTextContent('面接ログを取得できませんでした。')
    expect(screen.queryByRole('region', { name: '面接発話ログ' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    expect(await screen.findByRole('region', { name: '面接発話ログ' })).toBeInTheDocument()
    expect(screen.getByText('私は結論から説明しました。')).toBeInTheDocument()
    expect(getDetail.mock.calls).toEqual([[7, 1], [7, 1]])
  })

  it('別セッションに切り替えた後に届いた古い発話ログを表示しない', async () => {
    const makeReport = (sessionId: number): InterviewReport => ({
      session_id: sessionId,
      summary_text: '要点を伝えられています。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: JSON.stringify({ logic: '根拠となる発言です。' }),
      evidence_utterance_ids_json: JSON.stringify({ logic: sessionId }),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    })
    const makeDetail = (sessionId: number, text: string): InterviewDetail => ({
      session: {
        id: sessionId,
        user_id: 1,
        status: 'finished',
        language: 'ja',
        estimated_cost_usd: 0,
        template_version: '',
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
      utterances: [{
        id: sessionId,
        session_id: sessionId,
        role: 'user',
        text,
        created_at: '2026-01-01T00:00:00Z',
      }],
    })
    const oldDetail = makeDetail(7, '古いセッションの発言')
    let resolveOldDetail: (detail: InterviewDetail) => void = () => {
      throw new Error('Old detail request has not been initialized')
    }
    const pendingOldDetail = new Promise<InterviewDetail>((resolve) => {
      resolveOldDetail = resolve
    })
    jest.spyOn(interviewApi, 'getDetail').mockImplementation((sessionId) => (
      sessionId === 7 ? pendingOldDetail : Promise.resolve(makeDetail(8, '新しいセッションの発言'))
    ))
    jest.spyOn(interviewApi, 'getPhraseSuggestions').mockResolvedValue([])

    const { rerender } = render(<InterviewSummary report={makeReport(7)} userId={1} />)
    fireEvent.click(screen.getByRole('button', { name: '論理性の根拠発言を見る' }))

    rerender(<InterviewSummary report={makeReport(8)} userId={1} />)
    fireEvent.click(screen.getByRole('button', { name: '論理性の根拠発言を見る' }))

    expect(await screen.findByText('新しいセッションの発言')).toBeInTheDocument()
    await act(async () => {
      resolveOldDetail(oldDetail)
      await pendingOldDetail
    })
    expect(screen.queryByText('古いセッションの発言')).not.toBeInTheDocument()
  })

  // #2219: 暗い表示（theme="dark"）のときだけ、フォーカスの枠を明るい色にする印を付ける
  it('暗い表示では暗い面の印（data-surface="night"）を付け、明るい表示では付けない', () => {
    const report: InterviewReport = {
      session_id: 1,
      summary_text: '落ち着いて回答できていました。',
      scores_json: JSON.stringify({ logic: 4 }),
      evidence_json: '',
      strengths_json: JSON.stringify(['結論から話せる']),
      improvements_json: JSON.stringify(['数値を添える']),
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    const { container, rerender } = render(<InterviewSummary report={report} theme="dark" />)
    expect(container.querySelector('[data-surface="night"]')).not.toBeNull()
    rerender(<InterviewSummary report={report} theme="light" />)
    expect(container.querySelector('[data-surface="night"]')).toBeNull()
  })

  function suggestionReport(): InterviewReport {
    return {
      session_id: 1,
      summary_text: '落ち着いて回答できていました。',
      scores_json: '{}',
      evidence_json: '',
      strengths_json: '[]',
      improvements_json: '[]',
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
  }

  it('コピーに失敗したら警告を出し、コピー済みにはしない', async () => {
    jest.spyOn(interviewApi, 'getPhraseSuggestions').mockResolvedValue([
      { original: 'えーと', suggestions: ['結論から言うと'] },
    ])
    const writeText = jest.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    render(<InterviewSummary report={suggestionReport()} userId={1} />)
    fireEvent.click(await screen.findByRole('button', { name: '要約をコピー' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('コピーできませんでした。文章を選択して、手でコピーしてください。')
    expect(screen.queryByText('コピーしました')).not.toBeInTheDocument()
  })

  it('コピーできたらコピーしましたと知らせる', async () => {
    jest.spyOn(interviewApi, 'getPhraseSuggestions').mockResolvedValue([
      { original: 'えーと', suggestions: ['結論から言うと'] },
    ])
    const writeText = jest.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    render(<InterviewSummary report={suggestionReport()} userId={1} />)
    const button = await screen.findByRole('button', { name: '要約をコピー' })
    fireEvent.click(button)
    await act(async () => {})
    fireEvent.mouseOver(button)
    expect(await screen.findByText('コピーしました')).toBeInTheDocument()
  })
})
