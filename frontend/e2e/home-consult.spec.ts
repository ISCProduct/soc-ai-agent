import { test, expect, type Page } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'
import { BODY_FONT_SIZE } from '../lib/design-tokens'
import { createStudentMuiTheme, FOCUS_WIDTH, STUDENT_SURFACES, STUDENT_THEME_STORAGE_KEY, TOUCH_TARGET_MIN } from '../lib/student-theme'
import { contrast, parseColor } from '../tests/fixtures/contrast'

function json(body: unknown) {
  return { status: 200, contentType: 'application/json', body: JSON.stringify(body) }
}

function rgb(color: string) {
  const { r, g, b } = parseColor(color)
  return `rgb(${r}, ${g}, ${b})`
}

type HomeMock = { guidances?: unknown[]; schedule?: unknown[] }

// SOCAIAGENT-668: ホームを「相談中心」の3カラムにする（Figma 改善G）。
async function mockHome(page: Page, opts: HomeMock = {}) {
  await page.route('**/api/chat/history*', (route) => route.fulfill(json([])))
  await page.route('**/api/schedule', (route) => route.fulfill(json(opts.schedule ?? [])))
  await page.route('**/api/applications', (route) => route.fulfill(json({ applications: [] })))
  await page.route('**/api/bff/user/guidances', (route) => route.fulfill(json({ guidances: opts.guidances ?? [] })))
  await page.route('**/api/whats-new', (route) => route.fulfill(json([])))
  await page.route('**/api/resume/status', (route) =>
    route.fulfill(json({ has_document: true, latest_score: 90, needs_attention: false })),
  )
  await page.route('**/api/notifications*', (route) => route.fulfill(json({ notifications: [], unread_count: 0 })))
  await page.route('**/api/notifications/unread-count', (route) => route.fulfill(json({ unread_count: 0 })))
}

const OPTION = '就活の進め方がわからない'
const heading = (page: Page) => page.getByRole('heading', { level: 1, name: /こんにちは/ })
const rightPanel = (page: Page) => page.getByRole('complementary', { name: '先生からの案内・予定・お知らせ' })

test.describe('ホーム（相談中心・広い画面）', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await setupAuth(page, TEST_USER)
  })

  test('挨拶・4択・自由入力・進捗帯と、左サイドバー・右パネルの3カラムを出す', async ({ page }) => {
    await mockHome(page)
    await page.goto('/')

    await expect(heading(page)).toBeVisible({ timeout: 20000 })
    await expect(page.getByText('進路について、気軽に相談できます。')).toBeVisible()
    const options = page.getByRole('group', { name: 'はじめに、いまの気持ちに近いものを選んでください。' })
    await expect(options.getByRole('button')).toHaveCount(4)
    const option = options.getByRole('button', { name: OPTION })
    await expect(option).toHaveCSS('font-size', '14px')
    await expect(option).toHaveCSS('text-transform', 'none')
    const input = page.getByRole('textbox', { name: /自分の言葉で入力する/ })
    await expect(input).toBeVisible()
    await expect(input).toHaveCSS('font-size', '16px')
    await expect(input).toHaveCSS('line-height', '23px')
    await expect(page.getByRole('button', { name: '送る' })).toHaveCSS('text-transform', 'none')
    await expect(page.getByText('入力した内容にもとづいて、次の質問が変わります。')).toBeVisible()
    await expect(page.getByRole('region', { name: '診断の進み具合' }).getByText('判定の進み具合 0%')).toBeVisible()

    // 右パネルの3つの欄
    const panel = rightPanel(page)
    await expect(panel.getByRole('heading', { name: '先生から' })).toBeVisible()
    await expect(panel.getByRole('heading', { name: 'これからの予定' })).toBeVisible()
    await expect(panel.getByRole('heading', { name: 'お知らせ' })).toBeVisible()
    await expect(panel.getByText('予定はまだありません。')).toBeVisible()

    // 左サイドバー: 現在地はホーム。すべての項目にアイコンがある
    const nav = page.getByRole('navigation', { name: 'メニュー' }).last()
    await expect(nav.getByRole('link', { name: 'ホーム' })).toHaveAttribute('aria-current', 'page')
    const links = nav.getByRole('link')
    const count = await links.count()
    expect(count).toBeGreaterThanOrEqual(14)
    for (let i = 0; i < count; i++) {
      await expect(links.nth(i).locator('svg').first()).toBeAttached()
    }
  })

  test('選択肢を押すと、その文言が回答として送られ、チャット表示に切り替わる', async ({ page }) => {
    await mockHome(page)
    const posted: string[] = []
    const intents: Array<string | undefined> = []
    await page.route('**/api/chat', async (route) => {
      const body = JSON.parse(route.request().postData() ?? '{}')
      posted.push(body.message ?? '')
      intents.push(body.consult_intent)
      await route.fulfill(
        json({ response: 'ありがとうございます。次の質問です。', answered_questions: 1, total_questions: 15, judgment_percent: 18 }),
      )
    })

    await page.goto('/')
    await expect(heading(page)).toBeVisible({ timeout: 20000 })
    await page.getByRole('button', { name: OPTION }).click()

    await expect.poll(() => posted, { timeout: 10000 }).toEqual([OPTION])
    // 文言とあわせて、相談の意図（バックエンドへ保存される）も送る
    expect(intents).toEqual(['how_to_proceed'])
    // 診断が始まったので、チャット表示（自分の回答とAIの返答）になる。右パネルは残る
    const log = page.getByRole('log', { name: '自己分析チャットのやり取り' })
    await expect(log).toContainText(OPTION)
    await expect(log).toContainText('次の質問です')
    await expect(heading(page)).toHaveCount(0)
    await expect(rightPanel(page)).toBeVisible()
    // 判定の進み具合は、サーバーが返した値（18%）になる。サイドバーとチャットの上部の両方
    await expect(page.getByText('判定の進み具合 18%').first()).toBeVisible()
    await expect(page.getByRole('progressbar', { name: '自己分析の進み具合' }).first()).toHaveAttribute('aria-valuenow', '18')
  })

  test('自由入力は、入力した文章を送り、空のときは送れない', async ({ page }) => {
    await mockHome(page)
    const posted: string[] = []
    await page.route('**/api/chat', async (route) => {
      posted.push(JSON.parse(route.request().postData() ?? '{}').message ?? '')
      await route.fulfill(json({ response: '受け取りました', answered_questions: 1, total_questions: 15 }))
    })

    await page.goto('/')
    await expect(heading(page)).toBeVisible({ timeout: 20000 })
    await expect(page.getByRole('button', { name: '送る' })).toBeDisabled()
    await page.getByRole('textbox', { name: /自分の言葉で入力する/ }).fill('情報系の仕事に就きたい')
    await page.getByRole('button', { name: '送る' }).click()
    await expect.poll(() => posted, { timeout: 10000 }).toEqual(['情報系の仕事に就きたい'])
  })

  test('先生からの案内は右パネルに出て、「読みました」で既読にして消える', async ({ page }) => {
    await mockHome(page, {
      guidances: [{ id: 7, kind: 'low_match', message: '応募先を一緒に見直しましょう', created_at: '2026-10-01T00:00:00Z' }],
    })
    let dismissed = 0
    await page.route('**/api/bff/user/guidances/7/dismiss', async (route) => {
      dismissed++
      await route.fulfill(json({}))
    })

    await page.goto('/')
    const panel = rightPanel(page)
    await expect(panel.getByText('応募先を一緒に見直しましょう')).toBeVisible({ timeout: 20000 })
    const dismiss = panel.getByRole('button', { name: '読みました' })
    await expect(dismiss).toHaveCSS('text-transform', 'none')
    await dismiss.click()
    await expect(panel.getByText('応募先を一緒に見直しましょう')).toHaveCount(0)
    await expect(panel.getByText('先生からの案内はありません。')).toBeVisible()
    expect(dismissed).toBe(1)
  })

  test('案内の取得に失敗したら、その欄だけにエラーと再読み込みを出し、ほかの欄とメインは使える', async ({ page }) => {
    await mockHome(page)
    let fail = true
    await page.route('**/api/bff/user/guidances', (route) =>
      fail
        ? route.fulfill({ status: 500, contentType: 'application/json', body: '{}' })
        : route.fulfill(json({ guidances: [{ id: 1, kind: 'low_match', message: '応募先を一緒に見直しましょう', created_at: '2026-10-01T00:00:00Z' }] })),
    )

    await page.goto('/')
    const panel = rightPanel(page)
    await expect(panel.getByText('先生からの案内を読み込めませんでした')).toBeVisible({ timeout: 20000 })
    // 案内が失敗しても、予定の欄とメインの相談は使える
    await expect(panel.getByText('予定はまだありません。')).toBeVisible()
    await expect(page.getByRole('button', { name: OPTION })).toBeEnabled()

    fail = false
    await panel.getByRole('button', { name: '再読み込み' }).first().click()
    await expect(panel.getByText('応募先を一緒に見直しましょう')).toBeVisible()
    await expect(panel.getByText('先生からの案内を読み込めませんでした')).toHaveCount(0)
  })

  test('直近の予定は右パネルに出る', async ({ page }) => {
    const soon = new Date(Date.now() + 2 * 24 * 60 * 60 * 1000).toISOString()
    await mockHome(page, {
      schedule: [{ company_name: '株式会社テスト', stage: 'interview', title: '一次面接', scheduled_at: soon }],
    })
    await page.goto('/')
    await expect(rightPanel(page).getByRole('link', { name: /株式会社テスト 一次面接/ })).toBeVisible({ timeout: 20000 })
    await expect(rightPanel(page).getByRole('link', { name: '予定を追加する' })).toHaveAttribute('href', '/schedule')
  })
})

test.describe('ホーム（相談中心・狭い画面）', () => {
  test('スマホではヘッダーの通知ベルを操作できる', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await setupAuth(page, TEST_USER)
    await mockHome(page)
    await page.goto('/')

    const bell = page.getByRole('button', { name: '通知', exact: true })
    await expect(bell).toHaveCount(1)
    await expect(page.locator('header').getByRole('button', { name: '通知', exact: true })).toBeVisible()
    await expect(heading(page)).toBeVisible()
    await expect(page.getByText('IT業界キャリアエージェント', { exact: true })).toHaveCount(0)
    await expect(bell).toHaveCSS('border-radius', '12px')
    await expect(bell).toHaveCSS('width', '44px')

    await bell.click()
    const notifications = page.getByRole('dialog', { name: '通知一覧' })
    await expect(notifications.getByText(/新しい通知はありません/)).toBeVisible()
    await notifications.getByRole('button', { name: '通知を閉じる' }).click()
    await expect(bell).toBeFocused()

    await bell.click()
    await expect(notifications).toBeVisible()
    await page.setViewportSize({ width: 1024, height: 844 })
    await expect(notifications).toBeHidden()
    await expect(bell).toHaveCount(1)
    await expect(bell).toHaveCSS('position', 'fixed')
    await expect(bell).toHaveCSS('border-radius', '12px')
    await expect(bell).toHaveCSS('border-top-width', '1px')
    await expect(bell).toHaveCSS('width', '44px')
    await bell.click()
    await expect(notifications).toBeVisible()
    await notifications.getByRole('button', { name: '通知を閉じる' }).click()
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(page.locator('header').getByRole('button', { name: '通知', exact: true })).toBeVisible()
  })

  for (const mode of ['comfortable', 'high-contrast'] as const) {
    const surface = STUDENT_SURFACES[mode]
    const theme = createStudentMuiTheme(mode)
    const focus = FOCUS_WIDTH[mode]

    test(`${mode}: メニューの色の役割・角丸・キーボードフォーカスが共通基準に従う`, async ({ page }) => {
      await setupAuth(page, TEST_USER)
      await mockHome(page)
      await page.addInitScript(({ key, mode }) => window.localStorage.setItem(key, mode), { key: STUDENT_THEME_STORAGE_KEY, mode })

      for (const width of [375, 1440]) {
        await page.setViewportSize({ width, height: 900 })
        await page.goto('/')
        await expect(heading(page)).toBeVisible({ timeout: 20000 })
        if (width < 900) await page.getByRole('button', { name: 'メニューを開く' }).click()

        const drawer = page.locator('.MuiDrawer-paper:visible')
        const menu = drawer.getByRole('navigation', { name: 'メニュー' })
        const home = menu.getByRole('link', { name: 'ホーム', exact: true })
        const results = menu.getByRole('link', { name: 'マッチング結果', exact: true })
        await expect(results).toHaveCSS('color', rgb(surface.ink))
        await expect(results.locator('svg')).toHaveCSS('color', rgb(surface.sidebarIcon))
        await expect(home).toHaveCSS('color', rgb(surface.mark))
        await expect(home.locator('svg')).toHaveCSS('color', rgb(surface.mark))
        await expect(results).toHaveCSS('font-size', `${BODY_FONT_SIZE}px`)
        await expect(results).toHaveCSS('line-height', `${BODY_FONT_SIZE * Number(theme.typography.body1.lineHeight)}px`)
        await expect(results).toHaveCSS('border-radius', `${theme.shape.borderRadius}px`)
        await expect(drawer).toHaveCSS('box-shadow', 'none')

        await home.focus()
        await page.keyboard.press('Tab')
        await expect(results).toBeFocused()
        await expect(results).toHaveCSS('outline-width', `${focus}px`)
        await expect(results).toHaveCSS('outline-offset', `-${focus}px`)
        await expect(results).toHaveCSS('outline-color', rgb(theme.palette.primary.main))
      }
    })

    test(`${mode}: 結果画面でもメニュー行と下部ナビのキーボードフォーカスが見える`, async ({ page }) => {
      await setupAuth(page, TEST_USER)
      await page.route('**/api/chat/recommendations*', (route) => route.fulfill(json({ recommendations: [] })))
      await page.route('**/api/notifications*', (route) => route.fulfill(json({ notifications: [], unread_count: 0 })))
      await page.addInitScript(({ key, mode }) => window.localStorage.setItem(key, mode), { key: STUDENT_THEME_STORAGE_KEY, mode })
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/results?user_id=1&session_id=layout-check')

      const bottomNav = page.locator('.MuiBottomNavigation-root')
      await bottomNav.getByRole('button', { name: '診断' }).focus()
      await page.keyboard.press('Tab')
      const bottomAction = bottomNav.getByRole('button', { name: '結果' })
      await expect(bottomAction).toBeFocused()
      await expect(bottomAction).toHaveCSS('outline-width', `${focus}px`)
      await expect(bottomAction).toHaveCSS('outline-offset', `-${focus}px`)
      await expect(bottomAction).toHaveCSS('outline-color', rgb(theme.palette.primary.main))

      await page.getByRole('button', { name: 'メニューを開く' }).click()
      const menu = page.locator('.MuiDrawer-paper:visible').getByRole('navigation', { name: 'メニュー' })
      await menu.getByRole('link', { name: 'ホーム', exact: true }).focus()
      await page.keyboard.press('Tab')
      const results = menu.getByRole('link', { name: /マッチング結果/ })
      const history = menu.getByRole('link', { name: 'チャット履歴' })
      await expect(results).toBeFocused()
      await expect(results).toHaveCSS('outline-width', `${focus}px`)
      await expect(results).toHaveCSS('outline-offset', `-${focus}px`)
      await expect(results).toHaveCSS('outline-color', rgb(theme.palette.primary.main))
      await expect(history).toHaveCSS('min-height', `${TOUCH_TARGET_MIN}px`)
      expect((await history.boundingBox())!.height).toBeGreaterThanOrEqual(TOUCH_TARGET_MIN)

      await page.setViewportSize({ width: 1024, height: 768 })
      const sidebar = page.locator('.MuiDrawer-paper:visible').getByRole('navigation', { name: 'メニュー' })
      await expect(sidebar.getByRole('link', { name: 'マッチング結果' })).toHaveAttribute('aria-current', 'page')
      await expect(sidebar.getByRole('progressbar')).toHaveCount(0)
    })
  }

  test('高コントラストの進捗バーは地と塗りを見分けられ、0%と40%の幅を表示する', async ({ page }) => {
    const mode = 'high-contrast'
    const surface = STUDENT_SURFACES[mode]
    await setupAuth(page, TEST_USER)
    await mockHome(page)
    await page.addInitScript(({ key, mode }) => window.localStorage.setItem(key, mode), { key: STUDENT_THEME_STORAGE_KEY, mode })
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/')

    const progress = page.getByRole('progressbar', { name: '自己分析の進み具合' })
    const fill = progress.locator(':scope > div')
    await expect(progress).toHaveCSS('background-color', rgb(surface.tint))
    await expect(progress).toHaveCSS('border-top-color', rgb(surface.inkFaint))
    await expect(fill).toHaveCSS('background-color', rgb(surface.mark))
    expect(contrast(await fill.evaluate((el) => getComputedStyle(el).backgroundColor),
      await progress.evaluate((el) => getComputedStyle(el).backgroundColor))).toBeGreaterThanOrEqual(3)
    await expect(progress).toHaveAttribute('aria-valuenow', '0')
    await expect(fill).toHaveCSS('width', '0px')

    await page.evaluate(() => window.dispatchEvent(new CustomEvent('chatProgress', { detail: { judgmentPercent: 40 } })))
    await expect(progress).toHaveAttribute('aria-valuenow', '40')
    expect(await progress.evaluate((el) => el.firstElementChild!.getBoundingClientRect().width / el.clientWidth)).toBeCloseTo(0.4, 2)
  })

  test('モバイルも基準の16pxの文字・44pxの行を使い、末尾までスクロールしても閉じられる', async ({ page }) => {
    await setupAuth(page, TEST_USER)
    await mockHome(page)

    for (const width of [320, 375, 768]) {
      await page.setViewportSize({ width, height: 640 })
      await page.goto('/')
      await expect(heading(page)).toBeVisible({ timeout: 20000 })
      await page.getByRole('button', { name: 'メニューを開く' }).click()

      const drawer = page.locator('.MuiDrawer-paper:visible')
      const close = drawer.getByRole('button', { name: 'メニューを閉じる' })
      const menu = drawer.getByRole('navigation', { name: 'メニュー' })
      const home = menu.getByRole('link', { name: 'ホーム', exact: true })
      await expect(drawer).toHaveCSS('width', `${Math.min(360, width - 24)}px`)
      await expect(home).toHaveCSS('font-size', '16px')
      await expect(home).toHaveCSS('min-height', '44px')
      await expect(menu).toHaveCSS('overflow-y', 'auto')
      await expect(menu).toHaveCSS('scrollbar-width', 'none')
      await expect(close).toHaveCSS('width', '44px')
      await expect(close).toHaveCSS('height', '44px')
      const fade = drawer.getByTestId('menu-scroll-fade')
      await expect(fade).toBeVisible()
      await expect.poll(() => fade.evaluate((el) => {
        const fadeRect = el.getBoundingClientRect()
        const links = el.closest('.MuiDrawer-paper')!.querySelectorAll('nav a[href]')
        for (const link of links) {
          const rect = link.getBoundingClientRect()
          const top = Math.max(rect.top, fadeRect.top)
          const bottom = Math.min(rect.bottom, fadeRect.bottom)
          if (bottom - top < 2) continue
          // 矢印の外で、フェードとリンクが重なる位置がリンクに届くことを確かめる。
          const hit = document.elementFromPoint(rect.left + rect.width / 4, (top + bottom) / 2)
          return { overlaps: true, hitLink: hit?.closest('a[href]') === link }
        }
        return { overlaps: false, hitLink: false }
      })).toEqual({ overlaps: true, hitLink: true })
      const scrollDown = drawer.getByRole('button', { name: '下のメニュー項目を表示' })
      await expect(scrollDown).toBeVisible()
      await expect(scrollDown).toHaveText('')
      await expect(scrollDown).toHaveCSS('width', '44px')
      await expect(scrollDown).toHaveCSS('height', '44px')

      const before = await close.boundingBox()
      expect(before).not.toBeNull()
      await scrollDown.click()
      await expect.poll(() => menu.evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
      await menu.evaluate((el) => { el.scrollTop = el.scrollHeight })
      await expect(menu.getByRole('link', { name: 'プロフィール設定' })).toBeInViewport()
      await expect(drawer.getByTestId('menu-scroll-fade')).toHaveCount(0)
      await expect(scrollDown).toHaveCount(0)
      expect(await menu.evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
      const after = await close.boundingBox()
      expect(after).not.toBeNull()
      expect(Math.abs(after!.y - before!.y)).toBeLessThan(1)

      await close.click()
      await expect(close).not.toBeVisible()
    }
  })

  test('PCは280px幅・44pxの行を保ち、基準の16pxの文字を使う', async ({ page }) => {
    await setupAuth(page, TEST_USER)
    await mockHome(page)

    for (const width of [1024, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto('/')
      await expect(heading(page)).toBeVisible({ timeout: 20000 })
      const drawer = page.locator('.MuiDrawer-paper:visible')
      const home = drawer.getByRole('link', { name: 'ホーム', exact: true })
      await expect(drawer).toHaveCSS('width', '280px')
      await expect(home).toHaveCSS('font-size', '16px')
      await expect(home).toHaveCSS('min-height', '44px')
      await expect(drawer.getByRole('button', { name: 'メニューを閉じる' })).toHaveCount(0)

      const scroller = drawer.getByTestId('desktop-menu-scroll')
      await expect(scroller).toHaveCSS('scrollbar-width', 'none')
      await page.setViewportSize({ width, height: 640 })
      await expect(drawer.getByTestId('menu-scroll-fade')).toBeVisible()
      const scrollDown = drawer.getByRole('button', { name: '下のメニュー項目を表示' })
      await scrollDown.focus()
      await page.keyboard.press('Enter')
      await expect.poll(() => scroller.evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
      await scroller.evaluate((el) => { el.scrollTop = el.scrollHeight })
      await expect(drawer.getByRole('link', { name: 'プロフィール設定' })).toBeInViewport()
      await expect(drawer.getByTestId('menu-scroll-fade')).toHaveCount(0)
      await expect(drawer.getByRole('link', { name: 'プロフィール設定' })).toBeFocused()
      await scroller.evaluate((el) => { el.scrollTop = 0 })
      await expect(drawer.getByTestId('menu-scroll-fade')).toBeVisible()
      await page.setViewportSize({ width, height: 1600 })
      await expect(drawer.getByTestId('menu-scroll-fade')).toHaveCount(0)
    }
  })

  test('ゲスト名はスマホ・PCとも1行に収まり、ログアウトや閉じる操作と重ならない', async ({ page }) => {
    await setupAuth(page, { ...TEST_USER, name: 'Guest_random123456', is_guest: true })
    await mockHome(page)
    for (const width of [320, 375, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 640 })
      await page.goto('/')
      await expect(heading(page)).toBeVisible({ timeout: 20000 })
      if (width < 900) await page.getByRole('button', { name: 'メニューを開く' }).click()
      const drawer = page.locator('.MuiDrawer-paper:visible')
      const name = drawer.getByText('ゲストユーザー', { exact: true })
      await expect(name).toBeVisible()
      await expect(name).toHaveCSS('white-space', 'nowrap')
      expect(await name.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
      await expect(drawer.getByText('Guest_random123456', { exact: true })).toHaveCount(0)
      const nameBox = await name.boundingBox()
      const logout = drawer.getByRole('button', { name: 'ログアウト' })
      const logoutBox = await logout.boundingBox()
      expect(nameBox!.x + nameBox!.width).toBeLessThanOrEqual(logoutBox!.x)
      if (width < 900) {
        const close = drawer.getByRole('button', { name: 'メニューを閉じる' })
        const closeBox = await close.boundingBox()
        expect(logoutBox!.height).toBeGreaterThanOrEqual(TOUCH_TARGET_MIN)
        expect(logoutBox!.width).toBeGreaterThanOrEqual(TOUCH_TARGET_MIN)
        expect(parseFloat(await logout.evaluate((el) => getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(14)
        expect(closeBox!.x - (logoutBox!.x + logoutBox!.width)).toBeGreaterThanOrEqual(8)
        await close.click()
        await expect(name).not.toBeVisible()
        await expect(page.getByRole('button', { name: 'メニューを開く' })).toBeFocused()
      }
    }
  })

  test('右パネルは出さず、従来どおり上に「次にやること」を積む。メインの相談は同じ', async ({ page }) => {
    await page.setViewportSize({ width: 1100, height: 800 })
    await setupAuth(page, TEST_USER)
    await mockHome(page)
    await page.goto('/')

    await expect(heading(page)).toBeVisible({ timeout: 20000 })
    await expect(rightPanel(page)).toHaveCount(0)
    await expect(page.getByRole('region', { name: '次にやること' })).toBeVisible()
    await expect(page.getByRole('button', { name: OPTION })).toBeVisible()
  })
})
