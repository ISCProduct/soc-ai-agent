import { test, expect, type Page } from '@playwright/test'
import { contrast, over } from '../tests/fixtures/contrast'
import { setupAuth, TEST_USER } from './fixtures/auth'

const STORAGE_KEY = 'student-theme-mode'

async function useMode(page: Page, mode: 'comfortable' | 'high-contrast') {
  await page.addInitScript(([k, v]) => window.localStorage.setItem(k, v), [STORAGE_KEY, mode])
}

function esRewriteTitle(page: Page) {
  return page.getByRole('banner').getByText('ES添削・リライト', { exact: true })
}

// #1571 / #1572: 色の直書きをテーマ由来のトークンへ寄せた。
// 高コントラストを選んだら、テーマを経由していなかった画面の文字色も実際に変わること。
test.describe('学生画面の配色トークン', () => {
  test.beforeEach(async ({ page }) => {
    await setupAuth(page, TEST_USER)
  })

  test('ES添削: 高コントラストで見出しが純黒になる', async ({ page }) => {
    await page.goto('/es-rewrite')
    await expect(esRewriteTitle(page)).toHaveCSS('color', 'rgb(15, 23, 42)', { timeout: 15000 })

    await useMode(page, 'high-contrast')
    await page.goto('/es-rewrite')
    // 表示設定はマウント後に localStorage を読んで切り替わる。
    // 本文が見えた直後に読むと、切替前の色で落ちることがある。
    await expect(esRewriteTitle(page)).toHaveCSS('color', 'rgb(0, 0, 0)', { timeout: 15000 })
  })

  test('ES添削結果: 差分の凡例と本文が線で区別でき、色が表示設定に追従する', async ({ page }) => {
    const improvedText = 'チームで予約システムを開発しました。'
    await page.route('**/api/es/review/stream', route => route.fulfill({
      contentType: 'text/event-stream',
      body: [
        `data: ${JSON.stringify({ type: 'evaluation', result: { specificity_score: 7, star_score: 6, company_fit_score: null, length_balance_score: 5, feedback: 'fb', improved_text: '' } })}\n\n`,
        `data: ${JSON.stringify({ type: 'complete', result: { specificity_score: 7, star_score: 6, company_fit_score: null, length_balance_score: 5, feedback: 'fb', improved_text: '改善文' } })}\n\n`,
      ].join(''),
    }))
    await page.route('**/api/es/review', route => route.fulfill({ json: {
      specificity_score: 7,
      star_score: 6,
      length_balance_score: 5,
      improved_text: improvedText,
      feedback: '担当した作業を具体的に書くと、経験が伝わります。',
      improved_text_length: improvedText.length,
      improved_length_satisfied: false,
      improved_length_issue: 'short',
    } }))

    async function openResult() {
      await page.goto('/es-rewrite')
      await page.getByRole('button', { name: 'ES添削', exact: true }).click()
      const form = page.getByTestId('es-rewrite-form').filter({
        visible: true,
        has: page.getByText('ES添削 — 元の文章を入力', { exact: true }),
      })
      await form.getByPlaceholder(/チームで開発した経験/).fill('チームで文化祭に向けて試作品を開発しました。')
      await form.getByRole('button', { name: '添削する' }).click()
      await expect(page.getByText('改善後テキスト')).toBeVisible()
    }

    await openResult()
    const added = page.getByRole('group', { name: '追加箇所を示した改善後テキスト' }).locator('ins')
    const removed = page.getByRole('group', { name: '削除箇所と指摘箇所を示した元の文章' }).locator('del')
    const removedLabel = page.getByText('削除', { exact: true })
    const removedLegend = removedLabel.locator('..')
    await expect(page.getByRole('status').filter({ hasText: '生成された文章が元の文章より短くなりました' })).toBeVisible()
    await expect(removed).toHaveCSS('background-color', 'rgb(254, 226, 226)')
    await expect(removedLegend).toHaveCSS('background-color', 'rgb(254, 226, 226)')
    await expect(removed).toHaveCSS('text-decoration-line', 'line-through')
    await expect(removedLabel).toHaveCSS('text-decoration-line', 'line-through')
    const regularAdded = await added.evaluate(el => getComputedStyle(el).color)
    const regularRemoved = await removed.evaluate(el => getComputedStyle(el).color)
    const regularAddedBackground = await added.evaluate(el => getComputedStyle(el).backgroundColor)

    await useMode(page, 'high-contrast')
    await openResult()
    await expect(added).not.toHaveCSS('color', regularAdded, { timeout: 3000 })
    await expect(removed).not.toHaveCSS('color', regularRemoved)
    await expect(added).not.toHaveCSS('background-color', regularAddedBackground)
    await expect(removed).toHaveCSS('background-color', 'rgb(240, 240, 240)')
    await expect(removedLegend).toHaveCSS('background-color', 'rgb(240, 240, 240)')
    await expect(added).toHaveCSS('text-decoration-line', 'underline')
    await expect(removed).toHaveCSS('text-decoration-line', 'line-through')
    await expect(page.getByText('追加', { exact: true })).toHaveCSS('text-decoration-line', 'underline')
    await expect(removedLabel).toHaveCSS('text-decoration-line', 'line-through')
  })

  test('ESリライト結果: 通常表示ではSTAR項目ごとに淡い背景と左線を表示する', async ({ page }) => {
    const star = { situation: '文化祭の準備中でした。', task: '受付の混雑解消が課題でした。', action: '予約枠を設定しました。', result: '待ち時間が減りました。' }
    await page.route('**/api/es/rewrite', route => route.fulfill({ json: {
      rewritten_text: '文化祭の受付に予約枠を設定し、待ち時間を減らしました。',
      star,
    } }))

    async function openResult() {
      await page.goto('/es-rewrite')
      await page.getByRole('button', { name: 'ESリライト（STAR法）', exact: true }).click()
      const form = page.getByTestId('es-rewrite-form').filter({
        visible: true,
        has: page.getByText('ESリライト — 元の文章を入力', { exact: true }),
      })
      await form.getByPlaceholder(/チームで開発した経験/).fill('文化祭で受付を担当しました。')
      await form.getByRole('button', { name: '書き直す' }).click()
      await expect(page.getByText('STAR法 分解', { exact: true })).toBeVisible()
    }

    const items = [
      { initial: 'S', body: star.situation, rgb: '59, 130, 246' },
      { initial: 'T', body: star.task, rgb: '139, 92, 246' },
      { initial: 'A', body: star.action, rgb: '0, 114, 178' },
      { initial: 'R', body: star.result, rgb: '16, 185, 129' },
    ]
    await openResult()
    for (const { initial, body, rgb } of items) {
      const badge = page.getByText(initial, { exact: true })
      await expect(badge).toHaveCSS('background-color', `rgba(${rgb}, 0.082)`)
      await expect(page.getByText(body, { exact: true })).toHaveCSS('border-left-color', `rgba(${rgb}, 0.25)`)
      const { ink, background } = await badge.evaluate(el => {
        const style = getComputedStyle(el)
        return { ink: style.color, background: style.backgroundColor }
      })
      const { r, g, b } = over(background, '#ffffff')
      expect(contrast(ink, `rgb(${r}, ${g}, ${b})`), initial).toBeGreaterThanOrEqual(4.5)
    }

    await useMode(page, 'high-contrast')
    await openResult()
    for (const { initial, body } of items) {
      const badge = page.getByText(initial, { exact: true })
      await expect(badge).toHaveCSS('background-color', 'rgb(240, 240, 240)')
      const ink = await badge.evaluate(el => getComputedStyle(el).color)
      await expect(page.getByText(body, { exact: true })).toHaveCSS('border-left-color', ink)
      expect(contrast(ink, 'rgb(240, 240, 240)'), initial).toBeGreaterThanOrEqual(4.5)
    }
  })

  test('AI面接: 高コントラストで本文色と地の色が切り替わる', async ({ page }) => {
    await useMode(page, 'high-contrast')
    await page.goto('/interview')
    await expect(page.locator('body')).toBeVisible()
    // 同上。CSS変数は切替前だと既定の #0f172a / #f4f7fb のまま読める。
    await expect.poll(async () => page.evaluate(() => {
      const cs = getComputedStyle(document.documentElement)
      return { ink: cs.getPropertyValue('--ui-ink').trim(), paper: cs.getPropertyValue('--ui-paper').trim() }
    })).toEqual({ ink: '#000000', paper: '#ffffff' })
  })

  test('選考スケジュール: 高コントラストで上部の操作と通知一覧の角丸が変わる', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await useMode(page, 'high-contrast')
    await page.route('**/api/schedule', (route) => route.fulfill({ json: [] }))
    await page.route('**/api/notifications/unread-count', (route) => route.fulfill({ json: { unread_count: 0 } }))
    await page.route('**/api/notifications?*', (route) => route.fulfill({ json: { notifications: [], unread_count: 0 } }))
    await page.goto('/schedule')

    const bell = page.getByRole('button', { name: '通知', exact: true })
    // 空の一覧にも「予定を追加」があるので、上部の操作（ヘッダー）に絞る
    const header = page.getByRole('banner')
    for (const name of ['メニューを開く', '通知', '予定を追加', '予定を書き出す']) {
      await expect(header.getByRole('button', { name, exact: true })).toHaveCSS('border-radius', '4px')
    }
    await bell.click()
    await expect(page.getByRole('dialog', { name: '通知一覧' })).toHaveCSS('border-radius', '4px')
  })

  test('地の色はテーマ1箇所から配られ、既定は #f4f7fb', async ({ page }) => {
    await page.goto('/es-rewrite')
    await expect(esRewriteTitle(page)).toBeVisible({ timeout: 15000 })
    const paper = await page.evaluate(() =>
      getComputedStyle(document.documentElement).getPropertyValue('--ui-paper').trim(),
    )
    const body = await page.evaluate(() => getComputedStyle(document.body).backgroundColor)
    expect(paper).toBe('#f4f7fb')
    expect(body).toBe('rgb(244, 247, 251)')
  })
})

test.describe('プロフィールの GitHub スキル分析', () => {
  test.beforeEach(async ({ page }) => {
    await setupAuth(page, TEST_USER)
    await page.route('**/api/**', route => route.fulfill({ json: [] }))
  })

  test('連携済み: 画面を開いたまま配色を切り替え、キーボードで要約を展開できる', async ({ page }) => {
    const fullName = 'example/portfolio'
    await page.route('**/api/github/skills', route => route.fulfill({
      json: [{ Category: 'Frontend', Score: 80 }, { Category: 'Backend', Score: 35 }],
    }))
    await page.route('**/api/github/profile', route => route.fulfill({
      json: {
        profile: { GitHubLogin: 'example', TotalContributions: 7, PublicRepos: 1, Followers: 2 },
        repositories: [{ Name: 'portfolio', FullName: fullName, Language: 'TypeScript' }],
      },
    }))
    await page.route('**/api/github/repo/summaries', route => route.fulfill({
      json: [{ FullName: fullName, SummaryText: '作品を載せたページです。' }],
    }))

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/profile')
    const heading = page.getByRole('heading', { name: 'GitHub スキル分析' })
    const panel = heading.locator('xpath=ancestor::*[contains(@class,"MuiPaper-root")][1]')
    const axis = panel.locator('svg text').filter({ hasText: 'フロントエンド' })
    const chart = axis.locator('..')
    const axisScale = () => axis.evaluate(el => (el as SVGTextElement).getScreenCTM()?.a ?? 0)
    const legend = panel.getByText('フロントエンド 80.0')
    await expect(axis).toHaveCSS('fill', 'rgb(79, 195, 247)')
    await expect(legend).toHaveCSS('color', 'rgb(79, 195, 247)')
    await expect(chart).toHaveCSS('width', '288px')
    await expect(chart).toHaveCSS('height', '240px')
    await expect(axis).toHaveCSS('font-size', '10px')
    await expect.poll(axisScale).toBeCloseTo(1)

    await page.getByRole('radio', { name: /高コントラスト/ }).check()
    await expect(panel).toHaveCSS('background-color', 'rgb(0, 0, 0)')
    await expect(axis).toHaveCSS('fill', 'rgb(141, 235, 255)')
    await expect(legend).toHaveCSS('color', 'rgb(141, 235, 255)')
    await expect(panel.locator('svg text').filter({ hasText: 'バックエンド' })).toHaveCSS('fill', 'rgb(169, 240, 167)')
    await expect.poll(axisScale).toBeCloseTo(1)

    // 表示領域を 260px に絞っても、ラベルの余白を含めて比率を保って縮む。
    await chart.locator('..').evaluate(el => { el.style.maxWidth = '260px' })
    await expect(chart).toHaveCSS('width', '260px')
    await expect.poll(axisScale).toBeCloseTo(260 / 288)
    await chart.locator('..').evaluate(el => { el.style.removeProperty('max-width') })
    await page.setViewportSize({ width: 375, height: 900 })

    await expect.poll(() => chart.evaluate(el => {
      const bounds = el.getBoundingClientRect()
      const container = el.parentElement?.getBoundingClientRect()
      return !!container && bounds.right <= container.right + 1 &&
        Array.from(el.querySelectorAll('text')).every(text => {
          const label = text.getBoundingClientRect()
          return label.left >= bounds.left - 1 && label.right <= bounds.right + 1
        })
    })).toBe(true)

    const toggleSummary = panel.getByRole('button', { name: /portfolio/ })
    await toggleSummary.press('Enter')
    await expect(toggleSummary).toHaveAttribute('aria-expanded', 'true')
    await expect(panel.getByText('作品を載せたページです。')).toBeVisible()
    await toggleSummary.press('Space')
    await expect(toggleSummary).toHaveAttribute('aria-expanded', 'false')
    await expect(panel.getByText('作品を載せたページです。')).toHaveCount(0)
  })

  test('高コントラストの処理中は、無効な操作を点線の枠で判別できる', async ({ page }) => {
    await page.route('**/api/github/profile', route => route.fulfill({
      json: {
        profile: { GitHubLogin: 'example', TotalContributions: 7, PublicRepos: 2, Followers: 2 },
        repositories: [
          { Name: 'portfolio', FullName: 'example/portfolio', Language: 'TypeScript' },
          { Name: 'sandbox', FullName: 'example/sandbox', Language: 'Go' },
        ],
      },
    }))
    let finishSync = () => {}
    let finishSummary = () => {}
    const syncGate = new Promise<void>(resolve => { finishSync = resolve })
    const summaryGate = new Promise<void>(resolve => { finishSummary = resolve })
    await page.route('**/api/github/sync/wait', async route => {
      await syncGate
      await route.fulfill({ json: {} })
    })
    await page.route('**/api/github/repo/summarize', async route => {
      await summaryGate
      await route.fulfill({ json: { FullName: 'example/portfolio', SummaryText: '作品を載せたページです。' } })
    })
    await useMode(page, 'high-contrast')
    await page.goto('/profile')

    const refresh = page.getByRole('button', { name: '権限を更新' })
    await expect(refresh).toBeEnabled()
    await expect(refresh).toHaveCSS('outline-style', 'none')
    try {
      await page.getByRole('button', { name: '同期', exact: true }).click()
      await expect(refresh).toBeDisabled()
      await expect(refresh).toHaveCSS('outline-style', 'dashed')
      await expect(refresh).toHaveCSS('color', 'rgb(255, 255, 255)')
    } finally {
      finishSync()
    }
    await expect(refresh).toBeEnabled()

    const generate = page.getByRole('button', { name: 'AI要約を生成' })
    try {
      await generate.first().click()
      await expect(generate).toBeDisabled()
      await expect(generate).toHaveCSS('outline-style', 'dashed')
      await expect(generate).toHaveCSS('color', 'rgb(255, 255, 255)')
    } finally {
      finishSummary()
    }
    await expect(generate).toBeEnabled()
    await expect(generate).toHaveCSS('outline-style', 'none')
  })

  test('未連携: 高コントラストでも未連携の案内と連携ボタンが表示される', async ({ page }) => {
    await page.route('**/api/github/profile', route => route.fulfill({ status: 404, json: {} }))
    await useMode(page, 'high-contrast')
    await page.goto('/profile')

    const heading = page.getByRole('heading', { name: 'GitHub スキル分析' })
    const panel = heading.locator('xpath=ancestor::*[contains(@class,"MuiPaper-root")][1]')
    await expect(panel).toHaveCSS('background-color', 'rgb(0, 0, 0)')
    await expect(panel.getByText(/GitHubアカウントが連携されていません/)).toBeVisible()
    await expect(panel.getByRole('button', { name: 'GitHubと連携する' })).toBeEnabled()
  })

  test('取得中と取得失敗を表示し、再試行後の0件を案内する', async ({ page }) => {
    let finishLoading = () => {}
    const loadingGate = new Promise<void>(resolve => { finishLoading = resolve })
    let retry = false
    await page.route('**/api/github/skills', async route => {
      if (!retry) {
        await loadingGate
        await route.fulfill({ status: 500, json: {} })
        return
      }
      await route.fulfill({ json: [] })
    })
    await useMode(page, 'high-contrast')
    await page.goto('/profile')

    const loading = page.getByRole('status', { name: 'GitHub スキルを読み込み中' })
    try {
      await expect(loading).toBeVisible()
    } finally {
      finishLoading()
    }

    const error = page.getByRole('alert').filter({ hasText: 'スキルスコアの取得に失敗しました' })
    await expect(error).toBeVisible()
    retry = true
    await error.getByRole('button', { name: '再試行' }).press('Enter')
    await expect(page.getByText(/スキルデータがありません/)).toBeVisible()
    await expect(error).toHaveCount(0)
  })
})
