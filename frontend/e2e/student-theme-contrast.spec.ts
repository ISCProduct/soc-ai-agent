import { test, expect, type Page } from '@playwright/test'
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

    const loading = page.getByRole('progressbar', { name: 'GitHub スキルを読み込み中' })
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
