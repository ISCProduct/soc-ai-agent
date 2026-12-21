import { test, expect, type Page, type Route } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'

/**
 * AI 面接の本編フロー（開始 → Q&A → 提出 → レポート）の E2E（SOCAIAGENT-592 / #2043）。
 *
 * CI にはバックエンドも OpenAI も無いので、面接の API はすべてここでモックする。
 * /start-turn・/turn は本番と同じ multipart（JSON のメタ ＋ 音声）で返し、画面の解析
 * （parseMultipartResponse）から再生・発話ログへの反映までを通す。マイクとカメラは
 * Chromium の偽のデバイスを使い、録音（MediaRecorder）も実物で動かす。
 */

test.use({
  launchOptions: {
    args: [
      '--use-fake-ui-for-media-stream',
      '--use-fake-device-for-media-stream',
      // 面接官の音声（AudioContext / Audio 要素）は、自動実行だとユーザー操作の扱いにならず止まる
      '--autoplay-policy=no-user-gesture-required',
    ],
  },
  permissions: ['microphone', 'camera'],
})

// 面接画面は大きく、開発サーバーの初回コンパイルに時間がかかる
test.setTimeout(120_000)

const SESSION_ID = 101
const COMPANY = { id: 7, name: 'E2Eテスト株式会社', industry: '情報通信業', location: '東京都', description: '' }

const QUESTION_1 = '本日はよろしくお願いします。まず自己紹介をお願いします。'
const ANSWER_1 = '情報系の学科で、チーム開発の授業でリーダーを務めました。'
const QUESTION_2 = 'リーダーとして工夫したことを教えてください。'

const REPORT = {
  session_id: SESSION_ID,
  summary_text: '結論から話せており、具体的な経験に触れられていました。',
  scores_json: JSON.stringify({ logic: 4, specificity: 3, ownership: 4, communication: 4 }),
  evidence_json: '{}',
  strengths_json: JSON.stringify(['結論から話せている']),
  improvements_json: JSON.stringify(['数字で成果を示す']),
  created_at: '2026-11-13T05:00:00Z',
  updated_at: '2026-11-13T05:00:00Z',
}

/** 0.1 秒の無音の WAV。ブラウザが実際に再生できる音声を返す。 */
function silentWav(seconds = 0.1): Buffer {
  const sampleRate = 8000
  const samples = Math.round(sampleRate * seconds)
  const data = Buffer.alloc(samples * 2)
  const header = Buffer.alloc(44)
  header.write('RIFF', 0)
  header.writeUInt32LE(36 + data.length, 4)
  header.write('WAVE', 8)
  header.write('fmt ', 12)
  header.writeUInt32LE(16, 16)
  header.writeUInt16LE(1, 20)
  header.writeUInt16LE(1, 22)
  header.writeUInt32LE(sampleRate, 24)
  header.writeUInt32LE(sampleRate * 2, 28)
  header.writeUInt16LE(2, 32)
  header.writeUInt16LE(16, 34)
  header.write('data', 36)
  header.writeUInt32LE(data.length, 40)
  return Buffer.concat([header, data])
}

/** /start-turn・/turn と同じ形の multipart（1つ目が JSON のメタ、2つ目が音声）を返す。 */
async function fulfillTurn(route: Route, meta: Record<string, unknown>, audio?: number | Buffer) {
  const boundary = 'e2e-turn-boundary'
  const body = Buffer.concat([
    Buffer.from(`--${boundary}\r\nContent-Type: application/json\r\n\r\n${JSON.stringify(meta)}\r\n`),
    Buffer.from(`--${boundary}\r\nContent-Type: audio/wav\r\n\r\n`),
    Buffer.isBuffer(audio) ? audio : silentWav(audio),
    Buffer.from(`\r\n--${boundary}--\r\n`),
  ])
  await route.fulfill({ status: 200, headers: { 'Content-Type': `multipart/mixed; boundary=${boundary}` }, body })
}

type Options = {
  /** レポートを返すまでに「生成中（report なし）」を返す回数 */
  pendingPolls?: number
  /** 「生成中」の前にレポートの取得を失敗させる回数 */
  failedPolls?: number
  /** /turn を失敗させる */
  turnFails?: boolean
  /** 質問音声なしの応答で、文字回答欄を表示する */
  skipQuestionAudio?: boolean
  questionAudioSeconds?: number
  nextQuestionAudioSeconds?: number
  turnResponseGate?: Promise<void>
}

async function mockInterviewApis(page: Page, opts: Options = {}) {
  const calls = { turn: 0, finish: 0, detail: 0, lastTurnBody: null as Buffer | null }
  const json = (route: Route, body: unknown, status = 200) =>
    route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })

  await page.route('**/api/companies/interview-hints**', (route) => json(route, { hints: [] }))
  await page.route('**/api/companies?**', (route) => json(route, { companies: [COMPANY], total: 1 }))
  await page.route('**/api/user/weight-scores**', (route) => json(route, { weight_scores: [] }))
  await page.route('**/api/notifications**', (route) => json(route, { notifications: [], unread_count: 0 }))
  await page.route('**/api/bff/realtime/session-info', (route) => json(route, { session_minutes: 30, realtime_experiment: false }))

  await page.route('**/api/bff/interviews**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    const method = req.method()
    const session = { id: SESSION_ID, user_id: TEST_USER.user_id, status: 'in_progress', language: 'ja', created_at: '2026-11-13T05:00:00Z' }

    if (path === '/api/bff/interviews' && method === 'POST') return json(route, session)
    if (path === `/api/bff/interviews/${SESSION_ID}/start`) return json(route, { ...session, status: 'in_progress' })
    if (path === `/api/bff/interviews/${SESSION_ID}/start-turn`) {
      return fulfillTurn(
        route,
        { ai_text: QUESTION_1, total_questions: '3', question_source: 'plan' },
        opts.skipQuestionAudio ? Buffer.alloc(0) : opts.questionAudioSeconds,
      )
    }
    if (path === `/api/bff/interviews/${SESSION_ID}/turn`) {
      calls.turn++
      calls.lastTurnBody = req.postDataBuffer()
      await opts.turnResponseGate
      if (opts.turnFails) return json(route, { message: 'turn failed' }, 500)
      return fulfillTurn(route, { user_text: ANSWER_1, ai_text: QUESTION_2, total_questions: '3', question_source: 'plan' }, opts.nextQuestionAudioSeconds)
    }
    if (path === `/api/bff/interviews/${SESSION_ID}/finish`) {
      calls.finish++
      return json(route, { ...session, status: 'finished' })
    }
    if (path === `/api/bff/interviews/${SESSION_ID}` && method === 'GET') {
      calls.detail++
      const failed = opts.failedPolls ?? 0
      const pending = opts.pendingPolls ?? 0
      if (calls.detail <= failed) return json(route, { message: 'temporary error' }, 500)
      const ready = calls.detail > failed + pending
      return json(route, { session: { ...session, status: 'finished' }, utterances: [], ...(ready ? { report: REPORT } : {}) })
    }
    // 発話の保存・動画のアップロード・言い換え候補などは成功だけ返す
    return json(route, {})
  })
  return calls
}

/** 企業を選んでロビーへ進み、同意して面接に参加する。最初の質問が出るまで待つ。 */
async function joinInterview(page: Page) {
  await page.goto('/interview', { timeout: 60000 })
  await page.getByRole('button', { name: COMPANY.name }).click({ timeout: 30000 })
  await page.getByRole('button', { name: '面接を開始する' }).click()

  // ロビーは同意のチェックを画面内に持つ。同意するまで「面接を始める」は押せない
  await page.getByRole('checkbox', { name: /録画と会話の記録を/ }).check({ timeout: 30000 })
  await page.getByRole('button', { name: '面接を始める' }).click()

  await expect(page.getByText(QUESTION_1).first()).toBeVisible({ timeout: 30000 })
}

/** 「話す」で録音を始め、少し話してから送信する。 */
async function answerOnce(page: Page) {
  const talk = page.getByRole('button', { name: /話す/ })
  await expect(talk).toBeEnabled({ timeout: 30000 })
  await talk.click()
  // 録音中は、ボタンが「話し終わった」に変わり、面接官タイルに「録音中」の表示が出る
  await expect(page.getByText('録音中', { exact: true })).toBeVisible()
  // 偽のマイクの音声が録音に溜まるのを待つ（録音が空だと送信しない）
  await page.waitForTimeout(1500)
  await page.getByRole('button', { name: '話し終わった' }).click()
}

/** 「終了」を押し、確認ダイアログで「終了してレポートを見る」を選ぶ。 */
async function endInterview(page: Page) {
  await page.getByRole('button', { name: '終了' }).first().click()
  await page.getByRole('button', { name: '終了してレポートを見る' }).click()
}

test.describe('AI 面接の本編フロー', () => {
  test.beforeEach(async ({ page }) => {
    await setupAuth(page)
    // CI のコンテナには音声の出力先が無く、面接官の音声（Audio 要素）が「再生終了」を出さずに
    // 止まることがある（「面接官が発言中」のまま次へ進めない）。音の出力はこの E2E の対象では
    // ないので、音声の要素だけ、少し待って再生終了を出すようにする（カメラの video 要素は触らない）。
    await page.addInitScript(() => {
      // 出力先が無いと AudioContext.resume() が終わらないことがあり、play() まで進まない
      AudioContext.prototype.resume = function () {
        return Promise.resolve()
      }
      const original = HTMLMediaElement.prototype.play
      HTMLMediaElement.prototype.play = function (this: HTMLMediaElement) {
        if (!(this instanceof HTMLAudioElement)) return original.call(this)
        const el = this
        window.setTimeout(() => el.dispatchEvent(new Event('ended')), 200)
        return Promise.resolve()
      }
    })
  })

  test('開始 → 1問回答 → 次の質問 → 終了 → レポートの生成を待って表示する', async ({ page }) => {
    const calls = await mockInterviewApis(page, { pendingPolls: 1 })
    await joinInterview(page)

    await answerOnce(page)
    await expect(page.getByText(QUESTION_2).first()).toBeVisible({ timeout: 30000 })
    // 「記録」には、最初の質問・サーバーが文字起こしした回答・次の質問が積まれる
    await page.getByRole('button', { name: '記録' }).click()
    await expect(page.getByText(ANSWER_1).first()).toBeVisible()
    expect(calls.turn).toBe(1)

    await endInterview(page)
    // 終了 API を待たずにレポート画面へ進み、生成中を出す
    await expect(page.getByRole('heading', { name: 'レポートを作っています' })).toBeVisible({ timeout: 15000 })
    // ポーリング（3秒ごと）で2回目にレポートが届く
    await expect(page.getByText(REPORT.summary_text).first()).toBeVisible({ timeout: 20000 })
    expect(calls.finish).toBe(1)
  })

  test('レポートの取得が続けて失敗したら再試行を出し、押すと表示できる', async ({ page }) => {
    // 3回続けて失敗するとエラー（REPORT_POLL_MAX_CONSECUTIVE_FAILURES）。4回目以降は成功する
    await mockInterviewApis(page, { failedPolls: 3 })
    await joinInterview(page)
    const sidebar = page.getByRole('navigation', { name: 'メニュー', exact: true })
    await expect(sidebar).toBeHidden()
    await endInterview(page)
    await expect(sidebar).toBeVisible()

    await expect(page.getByText('レポート生成に失敗しました。')).toBeVisible({ timeout: 30000 })
    await page.getByRole('button', { name: '再試行' }).click()
    await expect(page.getByText(REPORT.summary_text).first()).toBeVisible({ timeout: 20000 })
  })

  test('回答の送信が失敗したら、面接を止めずにエラーを知らせる', async ({ page }) => {
    const calls = await mockInterviewApis(page, { turnFails: true })
    await joinInterview(page)

    await answerOnce(page)
    await expect.poll(() => calls.turn, { timeout: 15000 }).toBe(1)
    await expect(page.getByRole('alert').first()).toBeVisible({ timeout: 15000 })
    // 面接は続けられる（もう一度話せる）
    await expect(page.getByRole('button', { name: /話す/ })).toBeEnabled({ timeout: 15000 })
    await expect(page.getByText(QUESTION_2)).toHaveCount(0)
    // 「記録」は最初の質問だけ（失敗したターンの発話は積まない）
    await page.getByRole('button', { name: '記録' }).click()
    await expect(page.getByText(QUESTION_1).first()).toBeVisible()
    await expect(page.getByText(ANSWER_1)).toHaveCount(0)
  })

  test('高コントラストの配色が通話と結果に反映される', async ({ page }) => {
    await page.clock.install()
    await page.addInitScript(() => window.localStorage.setItem('student-theme-mode', 'high-contrast'))
    await mockInterviewApis(page, { skipQuestionAudio: true })
    await joinInterview(page)

    await expect(page.locator('[data-surface="night"]').first()).toHaveCSS('background-color', 'rgb(0, 0, 0)')
    await expect(page.getByText(QUESTION_1).first()).toHaveCSS('color', 'rgb(255, 255, 255)')

    const talk = page.getByRole('button', { name: /話す/ })
    await expect(talk).toBeEnabled()
    await expect(talk).toHaveCSS('background-color', 'rgb(23, 102, 172)')
    await talk.click()
    await expect(page.getByText('録音中', { exact: true })).toBeVisible()
    const answerTime = page.getByRole('progressbar', { name: '回答時間' })
    await expect(answerTime).toHaveCSS('background-color', 'rgb(41, 41, 41)')
    await expect(answerTime.locator('div')).toHaveCSS('background-color', 'rgb(112, 229, 176)')
    await page.clock.fastForward(125_000)
    await expect(answerTime.locator('div')).toHaveCSS('background-color', 'rgb(255, 209, 102)')
    await page.clock.fastForward(30_000)
    await expect(answerTime.locator('div')).toHaveCSS('background-color', 'rgb(255, 155, 165)')
    await expect(page.getByRole('button', { name: '話し終わった' })).toHaveCSS('background-color', 'rgb(179, 38, 53)')
    await expect(page.getByRole('textbox', { name: '文字で回答' })).toBeDisabled()
    await expect(page.locator('label', { hasText: '文字で回答' })).toHaveCSS('color', 'rgb(227, 227, 227)')

    await endInterview(page)
    await expect(page.getByText('改善点', { exact: true })).toHaveCSS('color', 'rgb(117, 64, 0)')
    await expect(page.getByText(REPORT.summary_text).first()).toBeVisible()
  })

  // #2219: 暗い面（カメラの枠）の MUI のボタンにも、キーボードのフォーカスで枠が描かれること。
  // 以前は ButtonBase の outline: 0 が勝ち、色だけ明るくしても太さ 0 で枠が出ていなかった（#2626 のレビュー）
  for (const [mode, width, ink] of [
    ['comfortable', '2px', 'rgb(232, 234, 237)'],
    ['high-contrast', '3px', 'rgb(255, 255, 255)'],
  ] as const) {
    test(`ロビーのカメラ・マイクのボタンに、キーボードのフォーカスで明るい色の枠が出る（${mode}）`, async ({ page }) => {
      await page.addInitScript((m) => window.localStorage.setItem('student-theme-mode', m), mode)
      await mockInterviewApis(page)
      await page.goto('/interview', { timeout: 60000 })
      await page.getByRole('button', { name: COMPANY.name }).click({ timeout: 30000 })
      await page.getByRole('button', { name: '面接を開始する' }).click()

      for (const name of [/カメラをオン\/オフする/, /マイクをオン\/オフする/]) {
        const button = page.getByRole('button', { name })
        await expect(button).toBeVisible({ timeout: 30000 })
        // キーボードで操作した後のフォーカス（:focus-visible）にする
        await page.keyboard.press('Shift')
        await button.focus()
        await expect.poll(async () => button.evaluate((el) => {
          const cs = getComputedStyle(el)
          return { style: cs.outlineStyle, width: cs.outlineWidth, color: cs.outlineColor }
        })).toEqual({ style: 'solid', width, color: ink })
      }
    })
  }
})

test.describe('AI 面接の読み上げ中の発話', () => {
  // デバイスの波形だけを制御する。アプリ側の再生、VAD、録音、送信は本番コードを通す。
  test.beforeEach(async ({ page }) => {
    await setupAuth(page)
    await page.addInitScript(() => {
      const getUserMedia = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
      navigator.mediaDevices.getUserMedia = async (constraints) => {
        const stream = await getUserMedia(constraints)
        if (!constraints?.audio) return stream
        for (const track of stream.getAudioTracks()) {
          stream.removeTrack(track)
          track.stop()
        }
        const ctx = new AudioContext()
        const oscillator = ctx.createOscillator()
        const gain = ctx.createGain()
        const mic = ctx.createMediaStreamDestination()
        gain.gain.value = 0
        oscillator.connect(gain).connect(mic)
        oscillator.start()
        stream.addTrack(mic.stream.getAudioTracks()[0])
        window.addEventListener('interview-test-voice', (event) => {
          const { duration, amplitude } = (event as CustomEvent<{ duration: number; amplitude: number }>).detail
          const now = ctx.currentTime
          gain.gain.cancelScheduledValues(now)
          gain.gain.setValueAtTime(amplitude, now)
          gain.gain.setValueAtTime(0, now + duration / 1000)
        })
        await ctx.resume()
        return stream
      }
    })
  })

  const speak = (page: Page, duration: number, amplitude = 0.18) => page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('interview-test-voice', { detail })),
    { duration, amplitude },
  )

  test('割り込み録音に失敗しても、回答し直して送信すると失敗案内が消える', async ({ page }, testInfo) => {
    await page.addInitScript(() => {
      const NativeAudioWorkletNode = window.AudioWorkletNode
      // 録音中の AudioWorklet の異常だけを再現し、失敗後の処理は本番コードを通す。
      window.AudioWorkletNode = class extends NativeAudioWorkletNode {
        constructor(context: BaseAudioContext, name: string, options?: AudioWorkletNodeOptions) {
          super(context, name, options)
          window.addEventListener('interview-test-processorerror', () => {
            this.dispatchEvent(new Event('processorerror'))
          }, { once: true })
        }
      }
    })
    let releaseTurn!: () => void
    const turnResponseGate = new Promise<void>((resolve) => { releaseTurn = resolve })
    const calls = await mockInterviewApis(page, { questionAudioSeconds: 12, nextQuestionAudioSeconds: 4, turnResponseGate })
    const failed = page.getByText('割り込み録音に失敗しました。「話す」を押して回答し直してください。')
    const unavailable = page.getByText('この環境では割り込めません。読み上げが終わったら「話す」を押してください。')
    const interrupt = page.getByRole('switch', { name: '読み上げ中の割り込み' })

    try {
      await joinInterview(page)
      await expect(page.getByText('話し始めると回答できます')).toBeVisible()
      await speak(page, 1150)
      await expect(page.getByRole('button', { name: '話し終わった' })).toBeEnabled()
      await page.evaluate(() => window.dispatchEvent(new Event('interview-test-processorerror')))
      await expect(failed).toBeVisible()
      await expect(interrupt).toBeDisabled()
      expect(calls.turn).toBe(0)
      const failedPath = testInfo.outputPath('recording-failed.png')
      await page.screenshot({ path: failedPath })
      await testInfo.attach('割り込み録音失敗直後', { path: failedPath, contentType: 'image/png' })

      await answerOnce(page)
      await expect.poll(() => calls.turn).toBe(1)
      await expect(page.getByRole('button', { name: '考えています' })).toBeDisabled()
      const retryPath = testInfo.outputPath('retry-thinking.png')
      await page.screenshot({ path: retryPath })
      await testInfo.attach('回答し直して送信中', { path: retryPath, contentType: 'image/png' })
      await expect(failed).toHaveCount(0)
      await expect(unavailable).toBeVisible()
      await expect(interrupt).toBeDisabled()
      for (const width of [375, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: width === 375 ? 812 : 900 })
        await expect(unavailable).toBeInViewport()
        await expect(interrupt).toBeInViewport()
        await testInfo.attach(`再回答送信中 ${width}px`, { body: await page.screenshot(), contentType: 'image/png' })
      }
      releaseTurn()

      await expect(page.getByText(QUESTION_2).first()).toBeVisible()
      await expect(page.getByText('面接官が質問しています', { exact: true })).toBeVisible()
      await expect(failed).toHaveCount(0)
      await expect(unavailable).toBeVisible()
      await expect(page.getByRole('button', { name: '話す' })).toBeEnabled({ timeout: 10000 })
      await expect(failed).toHaveCount(0)
      await expect(unavailable).toBeVisible()
      await expect(interrupt).toBeDisabled()
    } finally {
      releaseTurn()
    }
  })

  for (const mobile of [false, true]) {
    test(`${mobile ? 'スマートフォン' : 'PC'}で雑音では止まらず、発話の先頭と質問全文を残す`, async ({ page }, testInfo) => {
      if (mobile) await page.setViewportSize({ width: 375, height: 812 })
      const calls = await mockInterviewApis(page, mobile ? { questionAudioSeconds: 12 } : { nextQuestionAudioSeconds: 12 })
      await joinInterview(page)
      if (!mobile) await answerOnce(page)
      const question = mobile ? QUESTION_1 : QUESTION_2
      const previousTurns = mobile ? 0 : 1
      const hint = page.getByText('話し始めると回答できます', { exact: true })
      const interrupt = page.getByRole('switch', { name: '読み上げ中の割り込み' })
      const finishAnswer = page.getByRole('button', { name: '話し終わった' })
      await expect(hint).toBeVisible()
      await testInfo.attach('読み上げ中', { body: await page.screenshot(), contentType: 'image/png' })

      await speak(page, 180)
      await page.waitForTimeout(800)
      await expect(hint).toBeVisible()
      expect(calls.turn).toBe(previousTurns)

      await interrupt.uncheck()
      await speak(page, 900)
      await page.waitForTimeout(1050)
      await expect(finishAnswer).toHaveCount(0)
      await expect(page.getByText('面接官が質問しています', { exact: true })).toBeVisible()
      await interrupt.check()

      await page.getByRole('button', { name: '字幕' }).click()
      await expect(page.getByText(question, { exact: true })).toHaveCount(0)
      await expect(hint).toBeVisible()
      await speak(page, 1150)
      await expect(finishAnswer).toBeEnabled()
      await expect(hint).toHaveCount(0)
      await page.getByRole('button', { name: '記録' }).click()
      await expect(page.getByText(question, { exact: true })).toBeVisible()
      await testInfo.attach('割り込みで回答中', { body: await page.screenshot(), contentType: 'image/png' })
      if (!mobile) await finishAnswer.click()
      await expect.poll(() => calls.turn).toBe(previousTurns + 1)

      const body = calls.lastTurnBody
      expect(body).not.toBeNull()
      if (!body) throw new Error('音声の送信がありません')
      const wave = body.indexOf('RIFF')
      expect(wave).toBeGreaterThan(-1)
      expect(body.toString('ascii', wave + 8, wave + 12)).toBe('WAVE')
      const rate = body.readUInt32LE(wave + 24)
      const samples = body.readUInt32LE(wave + 40) / 2
      expect(samples / rate).toBeGreaterThanOrEqual(0.7)
      // 割り込みを確定した後だけを録ると、回答冒頭のこの区間に声は入らない。
      const prefix = Array.from({ length: Math.floor(rate * 0.5) }, (_, i) => body.readInt16LE(wave + 44 + i * 2))
      expect(prefix.filter((sample) => Math.abs(sample) > 1000).length).toBeGreaterThan(rate * 0.06)
    })
  }
})
