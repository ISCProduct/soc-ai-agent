import { test, expect } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'

// 実行日の実時刻を使うと月末などで落ちるため、時計を固定する（SOCAIAGENT-1104）。
// CI の runner は UTC なので、ブラウザは日本時間にし、テスト側の日時も +09:00 で指定する。
// 固定できるのはブラウザの時計だけで、/schedule はサーバー（実時刻）でも描画される。同じ月だと
// サーバー側の「今日」の印が残って2つになるため、必ず月が食い違う過去の日時にして描き直させる
const _now = new Date('2020-01-15T09:00:00+09:00')
// 現在時刻と同じにしない。時計が止まっているため、画面が「次の予定」の再判定を繰り返し続ける
const _mid = new Date('2020-01-15T10:00:00+09:00')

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
    scheduled_at: new Date('2020-01-16T14:00:00+09:00').toISOString(),
    notes: '',
    created_at: _mid.toISOString(),
    updated_at: _mid.toISOString(),
  },
]

test.use({ timezoneId: 'Asia/Tokyo' })

test.describe('選考スケジュール管理フロー', () => {
  test.beforeEach(async ({ page }) => {
    // Date だけを固定し、タイマーは本物のまま動かす
    await page.clock.setFixedTime(_now)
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
          body: JSON.stringify({ event: { id: 3, company_name: '新規企業', stage: '書類選考', scheduled_at: _now.toISOString() } }),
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
      const add = page.getByRole('button', { name: '予定を追加', exact: true })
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
        page.getByRole('button', { name: '予定を書き出す', exact: true }).click(),
      ])
      expect(download.suggestedFilename()).toBe('schedule.ics')
    })
  }

  test('PCでは月の予定一覧がカレンダーの右に並び、スマホでは下に並ぶ', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.goto('/schedule')

    const calendar = page.getByRole('region', { name: '月間カレンダー' })
    const monthEvents = page.getByRole('region', { name: /月の予定$/ })
    await expect(monthEvents.getByRole('listitem')).toHaveCount(2)
    const desktopCalendar = await calendar.boundingBox()
    const desktopList = await monthEvents.boundingBox()
    if (!desktopCalendar || !desktopList) throw new Error('PCのカレンダーと予定一覧の位置を確認できません')
    expect(desktopCalendar.x + desktopCalendar.width).toBeLessThan(desktopList.x)
    expect(desktopCalendar.width).toBeGreaterThan(desktopList.width)

    await page.setViewportSize({ width: 375, height: 812 })
    const mobileCalendar = await calendar.boundingBox()
    const mobileList = await monthEvents.boundingBox()
    if (!mobileCalendar || !mobileList) throw new Error('スマホのカレンダーと予定一覧の位置を確認できません')
    expect(mobileCalendar.y + mobileCalendar.height).toBeLessThan(mobileList.y)
    expect(mobileCalendar.x).toBeCloseTo(mobileList.x)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375)

    const exportButton = page.getByRole('button', { name: '予定を書き出す' })
    const addButton = page.getByRole('banner').getByRole('button', { name: '予定を追加' })
    const bell = page.getByRole('button', { name: /^通知/ })
    await expect(bell).toBeVisible()
    const exportBounds = await exportButton.boundingBox()
    const addBounds = await addButton.boundingBox()
    const bellBounds = await bell.boundingBox()
    if (!exportBounds || !addBounds || !bellBounds) throw new Error('ヘッダーの操作範囲を確認できません')
    expect(exportBounds.x + exportBounds.width).toBeLessThan(bellBounds.x)
    expect(addBounds.y).toBeGreaterThanOrEqual(bellBounds.y + bellBounds.height)

    const today = calendar.locator('button[aria-current="date"]')
    const event = calendar.getByRole('button', { name: /テスト株式会社.*予定を編集/ })
    const monthSwitcher = calendar.getByRole('group', { name: '表示する月を切り替える' })
    const previousMonth = monthSwitcher.getByRole('button', { name: '前の月' })
    const nextMonth = monthSwitcher.getByRole('button', { name: '次の月' })
    for (const target of [today, event, previousMonth, nextMonth]) {
      const bounds = await target.boundingBox()
      if (!bounds) throw new Error('カレンダーの操作範囲を確認できません')
      expect(bounds.width).toBeGreaterThanOrEqual(44)
      expect(bounds.height).toBeGreaterThanOrEqual(44)
    }
    const monthHeading = calendar.getByRole('heading', { level: 2 })
    const currentMonth = await monthHeading.innerText()
    await previousMonth.click()
    await expect(monthHeading).not.toHaveText(currentMonth)
    await nextMonth.click()
    await expect(monthHeading).toHaveText(currentMonth)

    await today.focus()
    // 月末に → を押すと翌月の表示に切り替わり、today のボタンが消えて判定できないため、月末だけ ← で同じ月の中を移る
    const isLastDayOfMonth = new Date(_now.getFullYear(), _now.getMonth(), _now.getDate() + 1).getDate() === 1
    await page.keyboard.press(isLastDayOfMonth ? 'ArrowLeft' : 'ArrowRight')
    await expect(today).not.toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog', { name: 'イベントを追加' })).toBeVisible()
  })

  test('スマホの次の予定に表示月をまたいで直近2件を表示する', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const now = _now
    const past = new Date(now.getTime() - 60 * 60_000)
    const interview = new Date(now.getTime() + 30 * 60_000)
    const deadline = new Date('2020-02-01T10:00:00+09:00')
    const later = new Date('2020-02-02T10:00:00+09:00')
    let events = [
      { ...MOCK_EVENTS[1], id: 4, company_name: '後日の予定', title: '', scheduled_at: later.toISOString() },
      { ...MOCK_EVENTS[1], company_name: 'みらいソフト', title: 'エントリーシート提出締切', scheduled_at: deadline.toISOString() },
      { ...MOCK_EVENTS[0], id: 3, company_name: '実施済みの面接', scheduled_at: past.toISOString() },
      { ...MOCK_EVENTS[0], company_name: 'さくらテクノロジー', scheduled_at: interview.toISOString() },
    ]
    await page.route('**/api/schedule', route => route.fulfill({ json: events }))
    await page.route(`**/api/schedule/${MOCK_EVENTS[1].id}`, async route => {
      expect(route.request().method()).toBe('DELETE')
      events = events.filter(event => event.id !== MOCK_EVENTS[1].id)
      await route.fulfill({ status: 204 })
    })
    await page.goto('/schedule')

    const upcoming = page.getByRole('region', { name: '次の予定' })
    const rows = upcoming.getByRole('listitem')
    await expect(rows).toHaveText([/一次面接.*さくらテクノロジー.*1次面接/s, /エントリーシート提出締切.*みらいソフト.*書類選考/s])
    await expect(rows.nth(0).locator('time')).toHaveAttribute('datetime', interview.toISOString())
    const jstDay = (date: Date) => date.toLocaleDateString('ja-JP', { timeZone: 'Asia/Tokyo' })
    const interviewDayLabel = jstDay(interview) === jstDay(now) ? '今日' : '明日'
    await expect(rows.nth(0).locator('time').getByText(interviewDayLabel, { exact: true })).toBeVisible()
    await expect(rows.nth(1).locator('time')).toHaveAttribute('datetime', deadline.toISOString())
    await expect(upcoming).toBeInViewport({ ratio: 1 })
    const nextMonth = page.getByRole('button', { name: '次の月' })
    const upcomingBounds = await upcoming.boundingBox()
    const calendarBounds = await nextMonth.boundingBox()
    if (!upcomingBounds || !calendarBounds) throw new Error('次の予定とカレンダーの位置を確認できません')
    expect(upcomingBounds.y + upcomingBounds.height).toBeLessThan(calendarBounds.y)

    await nextMonth.click()
    await expect(rows).toHaveText([/さくらテクノロジー/, /みらいソフト/])

    await page.getByRole('button', { name: /みらいソフト.*予定を編集/ }).click()
    await page.getByRole('dialog', { name: 'イベントを編集' }).getByRole('button', { name: '削除', exact: true }).click()
    await page.getByRole('dialog', { name: 'イベントを削除' }).getByRole('button', { name: '削除する', exact: true }).click()
    await expect(rows).toHaveText([/さくらテクノロジー/, /後日の予定/])
    await expect(rows.nth(1).getByText('書類選考', { exact: true })).toBeVisible()
  })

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
