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
  test('機能ページを直リンクで開いてもホームへ戻れる', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 800 })
    await setupAuth(page, TEST_USER)
    await mockHome(page, { schedule: [], applications: [], guidances: [] })
    await page.route('**/api/companies?*', (route) => route.fulfill(json({ companies: [], total: 0 })))

    await page.goto('/interview', { waitUntil: 'domcontentloaded' })
    await page.getByRole('link', { name: 'ホームへ戻る', exact: true }).click()
    await expect(page).toHaveURL('/')

    await page.goto('/privacy')
    await page.goto('/schedule')
    await page.getByRole('link', { name: 'ホームへ戻る', exact: true }).click()
    await expect(page).toHaveURL('/')
  })

  test('共通ヘッダーは操作が有効になる前後で同じ高さを保つ', async ({ page }) => {
    await setupAuth(page, TEST_USER)
    await page.setViewportSize({ width: 390, height: 800 })
    await page.route('**/api/applications*', (route) => route.fulfill(json({ applications: [] })))
    await page.route('**/api/notifications/unread-count', (route) => route.fulfill(json({ unread_count: 0 })))

    let releaseScripts = () => {}
    const scriptsReady = new Promise<void>((resolve) => { releaseScripts = resolve })
    await page.route(/\/_next\/static\/.*\.js(?:\?.*)?$/, async (route) => {
      await scriptsReady
      await route.continue()
    })

    const header = page.locator('[data-student-nav-header]')
    try {
      await page.goto('/applications', { waitUntil: 'commit' })
      await expect(header).toHaveCSS('height', '56px')
      await expect(header).toHaveCSS('--student-content-height', 'calc(100dvh - 56px)')
      await expect(header.getByRole('button')).toHaveCount(0)
    } finally {
      releaseScripts()
    }
    await expect(header.getByRole('button', { name: '通知', exact: true })).toBeVisible()
    await expect(header).toHaveCSS('height', '56px')
  })

  test('選考管理の共通ヘッダーで通知を開け、画面幅に応じたメニューで現在地が分かる', async ({ page }) => {
    await setupAuth(page, TEST_USER)
    await page.route('**/api/applications*', (route) => route.fulfill(json({ applications: [] })))
    await page.route('**/api/notifications/unread-count', (route) => route.fulfill(json({ unread_count: 0 })))
    await page.route('**/api/notifications?*', (route) => route.fulfill(json({ notifications: [], unread_count: 0 })))

    for (const width of [390, 899, 900, 1024, 1280]) {
      await page.setViewportSize({ width, height: 800 })
      await page.goto('/applications')
      const header = page.locator('[data-student-nav-header]')
      const menu = header.getByRole('button', { name: 'メニューを開く', exact: true })
      const nav = page.getByRole('navigation', { name: 'メニュー', exact: true })
      const bell = header.getByRole('button', { name: '通知', exact: true })
      await expect(bell).toBeVisible()
      await expect(page.getByRole('button', { name: '通知', exact: true })).toHaveCount(1)
      if (width === 1024) {
        await bell.click()
        const notifications = page.getByRole('dialog', { name: '通知一覧' })
        await expect(notifications).toBeVisible()
        await notifications.getByRole('button', { name: '通知を閉じる' }).click()
        await expect(notifications).toBeHidden()
      }

      if (width < 900) {
        await expect(nav).toBeHidden()
        await menu.click()
      } else {
        await expect(menu).toHaveCount(0)
      }
      await expect(nav).toHaveCount(1)
      const sidebar = page.locator('.MuiDrawer-paper').filter({ has: nav })
      await expect.poll(async () => (await sidebar.boundingBox())?.x).toBe(0)
      await expect(nav.getByRole('link', { name: 'ホーム', exact: true })).toHaveAttribute('href', '/')
      await expect(nav.getByRole('link', { name: /マッチング結果/ })).toBeVisible()
      const current = nav.locator('[aria-current="page"]')
      await expect(current).toHaveCount(1)
      await expect(current).toContainText('選考管理')
      await nav.getByRole('link', { name: 'ホーム', exact: true }).click()
      await expect(page).toHaveURL(/\/$/)
    }
  })
})
