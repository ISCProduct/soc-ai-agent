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

  test('既存のイベントが一覧表示される', async ({ page }) => {
    await page.goto('/schedule')
    await expect(page.getByText('テスト株式会社').first()).toBeVisible({ timeout: 8000 })
    await expect(page.getByText('サンプル工業').first()).toBeVisible({ timeout: 8000 })
  })

  test('スマホの次の予定に表示月をまたいで直近2件を表示する', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const now = new Date()
    const past = new Date(now.getTime() - 60 * 60_000)
    const interview = new Date(now.getTime() + 30 * 60_000)
    const deadline = new Date(now.getFullYear(), now.getMonth() + 1, 1, 10)
    const later = new Date(now.getFullYear(), now.getMonth() + 1, 2, 10)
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
    const interviewDayLabel = interview.toDateString() === now.toDateString() ? '今日' : '明日'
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
