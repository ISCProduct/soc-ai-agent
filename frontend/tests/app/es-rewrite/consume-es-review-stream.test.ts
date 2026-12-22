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
      onImproveError: (msg) => { expect(msg).toBe('改善失敗') },
    })
    expect(improved).toBe(false)
  })
})