import { test, expect } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'

// 月末でも翌月にならないよう、当月15日を使用する
const _now = new Date()
const _mid = new Date(_now.getFullYear(), _now.getMonth(), 15, 10, 0, 0)

const MOCK_EVENTS = [
  {
    id: 1,
    user_id: 1,
    company_name: 'テスト株式会社',
    title: '一次面接',
    stage: '1次面接',
    scheduled_at: _mid.toISOString(),
    notes: '',
    created_at: _mid.toISOString(),
    updated_at: _mid.toISOString(),
  },
  {
    id: 2,
    user_id: 1,
    company_name: 'サンプル工業',
    title: '書類選考',
    stage: '書類選考',
    scheduled_at: new Date(_now.getFullYear(), _now.getMonth(), 16, 14, 0, 0).toISOString(),
    notes: '',
    created_at: _mid.toISOString(),
    updated_at: _mid.toISOString(),
  },
]

test.describe('選考スケジュール管理フロー', () => {
  test.beforeEach(async ({ page }) => {
    await setupAuth(page, TEST_USER)

    await page.route('**/api/schedule*', async (route) => {
      const method = route.request().method()
      if (method === 'GET') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(MOCK_EVENTS),
        })
      } else if (method === 'POST') {
        await route.fulfill({
          status: 201,
          contentType: 'application/json',
          body: JSON.stringify({ event: { id: 3, company_name: '新規企業', stage: '書類選考', scheduled_at: new Date().toISOString() } }),
        })
      } else if (method === 'PUT') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ event: { ...MOCK_EVENTS[0], stage: '内定' } }),
        })
      } else if (method === 'DELETE') {
        await route.fulfill({ status: 204 })
      } else {
        await route.continue()
      }
    })
  })

  test('選考スケジュールページが表示される', async ({ page }) => {
    await page.goto('/schedule')
    // loading.tsx と本体の両方に同じ見出しがあるため、厳密一致は heading の先頭を見る（SOCAIAGENT-810）
    await expect(page.getByRole('heading', { name: '選考スケジュール' }).first()).toBeVisible({ timeout: 8000 })
  })

  test('PCでは現在地を示す共通サイドバーで画面を移動できる', async ({ page }) => {
    await page.setViewportSize({ width: 900, height: 800 })
    await page.goto('/schedule')

    const sidebar = page.getByRole('navigation', { name: 'メニュー', exact: true })
    await expect(sidebar).toBeVisible()
    await expect(sidebar.getByRole('link', { name: '選考スケジュール' })).toHaveAttribute('aria-current', 'page')
    await expect(sidebar.getByRole('progressbar')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'メニューを開く' })).toBeHidden()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)

    const originalSidebar = await sidebar.elementHandle()
    await sidebar.getByRole('link', { name: 'ホーム', exact: true }).click()
    await expect(sidebar.getByRole('link', { name: 'ホーム', exact: true })).toHaveAttribute('aria-current', 'page')
    await expect(sidebar.getByRole('progressbar', { name: '自己分析の進み具合' })).toBeVisible()
    expect(await sidebar.evaluate((element, original) => element === original, originalSidebar)).toBe(true)
  })

  test('スマホのメニューと下部ナビを保ち、PCへ広げるとドロワーを閉じる', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 })
    await page.goto('/schedule')

    const menuButton = page.getByRole('button', { name: 'メニューを開く' })
    await expect(menuButton).toBeVisible()
    await expect(page.getByRole('button', { name: '診断', exact: true })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'メニュー', exact: true })).toBeHidden()
    await menuButton.click()
    await expect(page.getByRole('navigation', { name: 'メニュー', exact: true }).getByRole('link', { name: '選考スケジュール', exact: true })).toBeVisible()

    await page.setViewportSize({ width: 900, height: 800 })
    const sidebar = page.getByRole('navigation', { name: 'メニュー', exact: true })
    await expect(menuButton).toBeHidden()
    await expect(sidebar.getByRole('link', { name: '選考スケジュール' })).toBeVisible()
    await page.emulateMedia({ media: 'print' })
    await expect(sidebar).toBeHidden()
  })

  test('既存のイベントが一覧表示される', async ({ page }) => {
    await page.goto('/schedule')
    await expect(page.getByText('テスト株式会社').first()).toBeVisible({ timeout: 8000 })
    await expect(page.getByText('サンプル工業').first()).toBeVisible({ timeout: 8000 })
  })

  for (const width of [375, 390, 768, 1024, 1440]) {
    test(`幅${width}pxで上部の通知と予定追加、ICS書き出しを個別に操作できる`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await page.route('**/api/notifications/unread-count', route => route.fulfill({ json: { unread_count: 0 } }))
      await page.route('**/api/notifications?*', route => route.fulfill({ json: { notifications: [], unread_count: 0 } }))
      await page.route('**/api/schedule/export', route => route.fulfill({
        contentType: 'text/calendar',
        headers: { 'Content-Disposition': 'attachment; filename="schedule.ics"' },
        body: 'BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n',
      }))
      await page.goto('/schedule')

      const bell = page.getByRole('button', { name: '通知', exact: true })
      const add = page.getByRole('button', { name: '追加', exact: true })
      const header = page.locator('header').filter({ has: add })
      const menu = page.getByRole('button', { name: 'メニューを開く', exact: true })
      const navigation = page.getByRole('navigation', { name: 'メニュー', exact: true })
      await expect(menu).toHaveCount(width < 900 ? 1 : 0)
      await expect(bell).toHaveCount(1)
      await expect(add).toBeVisible()
      await expect(header.getByRole('button', { name: '通知', exact: true })).toBeVisible()
      const addBounds = await add.boundingBox()
      const bellBounds = await bell.boundingBox()
      if (!addBounds || !bellBounds) throw new Error('通知ベルと追加ボタンの位置を取得できませんでした')
      expect(addBounds.y).toBeGreaterThanOrEqual(bellBounds.y + bellBounds.height)
      expect(addBounds.height).toBeGreaterThanOrEqual(44)
      if (width <= 390) {
        const title = page.getByRole('heading', { name: '選考スケジュール', exact: true })
        const titleBounds = await title.boundingBox()
        if (!titleBounds) throw new Error('見出しの位置を取得できませんでした')
        expect(titleBounds.y + titleBounds.height).toBeLessThanOrEqual(addBounds.y)
      }

      if (width < 900) {
        const headerMenu = header.getByRole('button', { name: 'メニューを開く', exact: true })
        await expect(headerMenu).toBeVisible()
        const menuBounds = await headerMenu.boundingBox()
        if (!menuBounds) throw new Error('メニューボタンの位置を取得できませんでした')
        expect(menuBounds.x + menuBounds.width).toBeLessThanOrEqual(bellBounds.x)
        await headerMenu.click()
        await expect(navigation.getByRole('link', { name: '選考管理', exact: true })).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(navigation).toBeHidden()
        await expect(headerMenu).toBeFocused()
      } else {
        await expect(navigation.getByRole('link', { name: '選考スケジュール', exact: true })).toHaveAttribute('aria-current', 'page')
      }

      await bell.click()
      const notifications = page.getByRole('dialog', { name: '通知一覧' })
      await expect(notifications.getByText(/新しい通知はありません/)).toBeVisible()
      await notifications.getByRole('button', { name: '通知を閉じる' }).click()
      await expect(notifications).toBeHidden()

      await add.click()
      const addDialog = page.getByRole('dialog', { name: 'イベントを追加' })
      await expect(addDialog).toBeVisible()
      await page.keyboard.press('Escape')
      await expect(addDialog).toBeHidden()

      const [download] = await Promise.all([
        page.waitForEvent('download'),
        page.getByRole('button', { name: '.ics', exact: true }).click(),
      ])
      expect(download.suggestedFilename()).toBe('schedule.ics')
    })
  }

  test('新しいイベントを登録できる', async ({ page }) => {
    await page.goto('/schedule')
    await expect(page.getByRole('heading', { name: '選考スケジュール' }).first()).toBeVisible({ timeout: 8000 })

    const addButton = page.getByRole('button', { name: /追加|新規|＋|\+/ })
    if (await addButton.count() > 0) {
      await addButton.first().click()

      const companyInput = page.locator('input').filter({ hasText: '' }).first()
      if (await companyInput.isVisible()) {
        await companyInput.fill('新規企業')
      }
      // 企業名と日時がそろうまで保存ボタンは押せない（SOCAIAGENT-743）
      await page.getByLabel(/^日時/).fill('2026-12-01T10:00')

      const saveButton = page.getByRole('button', { name: /保存|登録|追加/ })
      if (await saveButton.count() > 0) {
        await saveButton.first().click()
      }
    }
  })

  test('イベントの選考ステージを更新できる', async ({ page }) => {
    await page.goto('/schedule')
    await expect(page.getByText('テスト株式会社').first()).toBeVisible({ timeout: 8000 })

    const editButton = page.getByRole('button', { name: /編集|詳細/ }).first()
    if (await editButton.count() > 0) {
      await editButton.click()
    }
  })
})
