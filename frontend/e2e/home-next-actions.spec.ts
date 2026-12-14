import { test, expect, type Page } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'
import { mockChatHistory, mockEmptyChatAuxRoutes } from './fixtures/chat'

function json(body: unknown) {
  return { status: 200, contentType: 'application/json', body: JSON.stringify(body) }
}

async function mockHome(page: Page, opts: { schedule: unknown[]; applications: unknown[]; guidances: unknown[] }) {
  await mockChatHistory(page, [])
  await mockEmptyChatAuxRoutes(page)
  const noLimit = { limit_usd: 0, remaining_usd: 0 }
  await page.route('**/api/user/ai-budget', (route) => route.fulfill(json({
    allowed: true, school_blocked: false, limit_configured: false,
    user: { daily: noLimit, monthly: noLimit },
  })))
  await page.route('**/api/schedule', (route) => route.fulfill(json(opts.schedule)))
  await page.route('**/api/applications', (route) => route.fulfill(json({ applications: opts.applications })))
  await page.route('**/api/bff/user/guidances', (route) => route.fulfill(json({ guidances: opts.guidances })))
  await page.route('**/api/resume/status', (route) =>
    route.fulfill(json({ has_document: false, latest_score: null, needs_attention: true })),
  )
}

// #1576: ホームで「次にやること」が分かり、お知らせが積み重なってチャットを押し下げない。
// 右パネルが無い狭い画面（lg 未満）では、従来どおり上に「次にやること」とお知らせを積む。
// 広い画面（3カラム）は home-consult.spec.ts で検査する。
test.describe('ホームの次にやること（狭い画面）', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1100, height: 800 })
    await setupAuth(page, TEST_USER)
  })

  test('直近の予定を1件目に出し、残りは件数と操作ボタンで示す', async ({ page }) => {
    const soon = new Date(Date.now() + 2 * 24 * 60 * 60 * 1000).toISOString()
    await mockHome(page, {
      schedule: [{ company_name: '株式会社テスト', stage: 'interview', title: '一次面接', scheduled_at: soon }],
      applications: [{ company_name: '内定商事', status: 'offered' }],
      guidances: [],
    })

    await page.goto('/')
    const bar = page.getByRole('region', { name: '次にやること' })
    await expect(bar).toContainText('株式会社テスト 一次面接', { timeout: 15000 })
    await expect(bar).toContainText('（ほか1件）')
    await bar.getByRole('link', { name: '予定を確認する' }).click()
    await expect(page).toHaveURL(/\/schedule$/)
  })

  test('予定が無ければ理由と登録への導線を出す', async ({ page }) => {
    await mockHome(page, { schedule: [], applications: [], guidances: [] })

    await page.goto('/')
    const bar = page.getByRole('region', { name: '次にやること' })
    await expect(bar).toContainText('直近2週間の予定はありません', { timeout: 15000 })
    await expect(bar.getByRole('link', { name: '予定を登録' })).toHaveAttribute('href', '/schedule')
  })

  test('お知らせが複数あっても1件だけ出し、残りは開閉できる', async ({ page }) => {
    await mockHome(page, {
      schedule: [],
      applications: [],
      guidances: [{ id: 1, kind: 'low_match', message: '応募先を一緒に見直しましょう', created_at: '2026-10-01T00:00:00Z' }],
    })

    await page.goto('/')
    await expect(page.getByText('応募先を一緒に見直しましょう')).toBeVisible({ timeout: 15000 })
    const toggle = page.getByRole('button', { name: /ほか\d+件のお知らせを表示/ })
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    // 履歴書リマインダは折りたたまれていて見えない
    const resumeLink = page.getByRole('link', { name: '履歴書を確認する' })
    await expect(resumeLink).toBeHidden()

    await toggle.click()
    await expect(page.getByRole('button', { name: 'お知らせを1件だけ表示' })).toHaveAttribute('aria-expanded', 'true')
    await expect(resumeLink).toBeVisible()
  })
})

test.describe('全画面メニュー', () => {
  for (const width of [375, 768]) {
    test(`${width}pxでホームと選考スケジュールのメニューが右側から開く`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 })
      await setupAuth(page, TEST_USER)
      await mockHome(page, { schedule: [], applications: [], guidances: [] })

      const trigger = page.getByRole('button', { name: 'メニューを開く', exact: true })
      const homeMenu = page.getByRole('navigation', { name: 'メニュー', exact: true })
      await page.goto('/', { waitUntil: 'domcontentloaded' })
      await expect(trigger).toBeVisible()
      const homePosition = (await trigger.boundingBox())!
      expect(width - homePosition.x - homePosition.width).toBeLessThan(24)
      expect(homePosition.y).toBeLessThan(56)
      await trigger.click()
      await expect(homeMenu.getByRole('link', { name: 'ホーム', exact: true })).toHaveAttribute('aria-current', 'page')
      const drawerOffset = (menu: typeof homeMenu) => menu.evaluate((el) => {
        const paper = el.closest('.MuiDrawer-paper')
        return paper ? Math.abs(window.innerWidth - paper.getBoundingClientRect().right) : Infinity
      })
      await expect.poll(() => drawerOffset(homeMenu)).toBeLessThan(1)
      await homeMenu.getByRole('link', { name: '選考スケジュール', exact: true }).click()
      await expect(page).toHaveURL(/\/schedule$/)
      const schedulePosition = (await trigger.boundingBox())!
      expect(width - schedulePosition.x - schedulePosition.width).toBeLessThan(24)
      expect(schedulePosition.y).toBeGreaterThan(600)

      await trigger.click()
      const featureMenu = page.getByRole('navigation', { name: '画面の切り替え' })
      await expect(featureMenu.getByRole('link', { name: 'マッチング結果' })).toBeVisible()
      await expect(featureMenu.locator('[aria-current="page"]')).toContainText('選考スケジュール')
      await expect.poll(() => drawerOffset(featureMenu)).toBeLessThan(1)
    })
  }

  test('直リンクした機能ページでもロゴと戻るリンクでホームへ遷移する', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 800 })
    await setupAuth(page, TEST_USER)
    await mockHome(page, { schedule: [], applications: [], guidances: [] })

    await page.route('**/api/companies?*', (route) => route.fulfill(json({ companies: [], total: 0 })))
    await page.goto('/interview', { waitUntil: 'domcontentloaded' })
    await page.getByRole('link', { name: 'IT業界キャリアエージェントのホームへ', exact: true }).click()
    await expect(page).toHaveURL('/')

    await page.goto('/privacy')
    await page.goto('/schedule')
    await page.getByRole('link', { name: 'ホームへ戻る', exact: true }).click()
    await expect(page).toHaveURL('/')

    await page.goto('/schedule')
    for (const width of [1024, 1440]) {
      await page.setViewportSize({ width, height: 800 })
      const sidebar = page.getByRole('navigation', { name: 'メニュー', exact: true })
      await expect(sidebar.getByRole('link', { name: 'ホーム', exact: true })).toHaveAttribute('href', '/')
      await expect(page.getByRole('button', { name: 'メニューを開く', exact: true })).toBeHidden()
    }
  })
})
