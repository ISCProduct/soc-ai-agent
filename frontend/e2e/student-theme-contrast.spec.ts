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

    await page.setViewportSize({ width: 375, height: 900 })
    await page.goto('/profile')
    const heading = page.getByRole('heading', { name: 'GitHub スキル分析' })
    const panel = heading.locator('xpath=ancestor::*[contains(@class,"MuiPaper-root")][1]')
    const axis = panel.locator('svg text').filter({ hasText: 'フロントエンド' })
    const legend = panel.getByText('フロントエンド 80.0')
    await expect(axis).toHaveCSS('fill', 'rgb(79, 195, 247)')
    await expect(legend).toHaveCSS('color', 'rgb(79, 195, 247)')

    await page.getByRole('radio', { name: /高コントラスト/ }).check()
    await expect(panel).toHaveCSS('background-color', 'rgb(0, 0, 0)')
    await expect(axis).toHaveCSS('fill', 'rgb(141, 235, 255)')
    await expect(legend).toHaveCSS('color', 'rgb(141, 235, 255)')
    await expect(panel.locator('svg text').filter({ hasText: 'バックエンド' })).toHaveCSS('fill', 'rgb(169, 240, 167)')

    const toggleSummary = panel.getByRole('button', { name: /portfolio/ })
    await toggleSummary.press('Enter')
    await expect(toggleSummary).toHaveAttribute('aria-expanded', 'true')
    await expect(panel.getByText('作品を載せたページです。')).toBeVisible()
    await toggleSummary.press('Space')
    await expect(toggleSummary).toHaveAttribute('aria-expanded', 'false')
    await expect(panel.getByText('作品を載せたページです。')).toHaveCount(0)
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
