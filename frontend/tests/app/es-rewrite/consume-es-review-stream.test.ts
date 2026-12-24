import { consumeEsReviewStream } from '@/app/es-rewrite/consume-es-review-stream'

function sseResponse(lines: string[]) {
  const body = lines.join('')
  return new Response(
    new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(body))
        controller.close()
      },
    }),
    { status: 200 },
  )
}

describe('consumeEsReviewStream', () => {
  it('evaluation の後に complete を届ける', async () => {
    const phases: string[] = []
    const partial = { specificity_score: 7, star_score: 6, company_fit_score: null, length_balance_score: 5, feedback: 'a', improved_text: '' }
    const full = { ...partial, improved_text: 'b' }
  const res = sseResponse([
      `data: ${JSON.stringify({ type: 'evaluation', result: partial })}\n\n`,
      `data: ${JSON.stringify({ type: 'complete', result: full })}\n\n`,
    ])

    await consumeEsReviewStream(res, {
      onEvaluation: () => { phases.push('evaluation') },
      onComplete: () => { phases.push('complete') },
      onImproveError: () => { phases.push('improve_error') },
    })

    expect(phases).toEqual(['evaluation', 'complete'])
  })

  it('improve_error で評価は残し改善側だけ知らせる', async () => {
    let improved = false
    const onImproveError = jest.fn()
    const res = sseResponse([
      `data: ${JSON.stringify({
        type: 'evaluation',
        result: { specificity_score: 7, star_score: 6, company_fit_score: null, length_balance_score: 5, feedback: 'a', improved_text: '' },
      })}\n\n`,
      `data: ${JSON.stringify({ type: 'improve_error', message: '改善失敗' })}\n\n`,
    ])

    await consumeEsReviewStream(res, {
      onEvaluation: () => undefined,
      onComplete: () => { improved = true },
      onImproveError,
    })
    expect(onImproveError).toHaveBeenCalledTimes(1)
    expect(onImproveError).toHaveBeenCalledWith('改善失敗')
    expect(improved).toBe(false)
  })

  it('日本語の文字の途中でチャンクが切れても文字化けしない', async () => {
    const bytes = new TextEncoder().encode(
      `data: ${JSON.stringify({ type: 'complete', result: { feedback: '評価の講評です' } })}\n\n`,
    )
    const cut = bytes.indexOf(0xe8) + 1 // 「評」の第1バイトの直後
    const res = new Response(
      new ReadableStream({
        start(controller) {
          controller.enqueue(bytes.slice(0, cut))
          controller.enqueue(bytes.slice(cut))
          controller.close()
        },
      }),
      { status: 200 },
    )
    const onComplete = jest.fn()
    await consumeEsReviewStream(res, { onEvaluation: () => undefined, onComplete, onImproveError: () => undefined })
    expect(onComplete.mock.calls[0][0].feedback).toBe('評価の講評です')
  })

  it('ハートビートのコメント行を挟んでも結果を読める', async () => {
    const partial = { specificity_score: 7, star_score: 6, company_fit_score: null, length_balance_score: 5, feedback: 'a', improved_text: '' }
    const res = sseResponse([
      ': keepalive\n\n',
      `data: ${JSON.stringify({ type: 'evaluation', result: partial })}\n\n`,
      ': keepalive\n\n',
      `data: ${JSON.stringify({ type: 'complete', result: { ...partial, improved_text: 'b' } })}\n\n`,
    ])
    const onEvaluation = jest.fn()
    const onComplete = jest.fn()

    await consumeEsReviewStream(res, { onEvaluation, onComplete, onImproveError: () => undefined })

    expect(onEvaluation).toHaveBeenCalledTimes(1)
    expect(onComplete.mock.calls[0][0].improved_text).toBe('b')
  })
})
