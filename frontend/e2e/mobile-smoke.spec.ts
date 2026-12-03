import { test, expect, type Page } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'

// 学生の主な画面を、スマホ・タブレットの端末の大きさで開くスモーク（SOCAIAGENT-593）。
//
// playwright.config.ts の mobile-pixel5・mobile-iphone・tablet-ipad のプロジェクトだけで動く
// （デスクトップの chromium のプロジェクトの testMatch には入れていない）。
// 端末ごとの幅・高さ・タッチ・UA は、各プロジェクトの devices の設定で決まる。
//
// 見ていること（どの端末でも崩れてはいけないもの）:
// - 画面の見出しが出る
// - 横方向にはみ出さない（横スクロールが出ない）
// - 下部ナビ（md 未満で出る）の5項目が、どれも画面の中に収まる
//
// 320px などの細かい幅ごとの確認は responsive-layout.spec.ts・profile-layout.spec.ts に残している。

const SCREENS: [path: string, heading: string][] = [
  ['/schedule', '選考スケジュール'],
  ['/applications', '選考管理'],
  ['/chat-history', 'チャット履歴'],
  ['/scout', '受け取ったスカウト'],
]

// CI ではバックエンドが起動していない。未モックの API は空の応答ですぐ返す（responsive-layout.spec.ts と同じ）
async function stubApi(page: Page) {
  await page.route('**/api/**', (route) => {
    if (new URL(route.request().url()).pathname === '/api/auth/session') return route.continue()
    const path = new URL(route.request().url()).pathname
    // スカウトの一覧は配列ではなく { items, total } で返す
    if (path.startsWith('/api/bff/user/scouts')) {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: [], total: 0, blocked_company_ids: [] }) })
    }
    return route.request().method() === 'GET'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: '[]' })
      : route.fulfill({ status: 204, body: '' })
  })
}

test.describe('スマホ・タブレットのスモーク', () => {
  test.beforeEach(async ({ page }) => {
    await stubApi(page)
    await setupAuth(page, TEST_USER)
  })

  for (const [path, heading] of SCREENS) {
    test(`${path} は見出しが出て、横にはみ出さず、下部ナビが画面内に収まる`, async ({ page }) => {
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible({ timeout: 20000 })

      const width = page.viewportSize()!.width
      const scrollWidth = await page.evaluate(() => document.scrollingElement!.scrollWidth)
      expect(scrollWidth, `${path}: 横スクロールが出ない（画面幅 ${width}px）`).toBeLessThanOrEqual(width + 1)

      // 下部ナビは md（900px）未満で出る。この3端末はどれも 900px 未満
      const nav = page.locator('.MuiBottomNavigationAction-root')
      await expect(nav).toHaveCount(5)
      const boxes = await nav.evaluateAll((els) =>
        els.map((e) => {
          const r = e.getBoundingClientRect()
          return { label: (e as HTMLElement).innerText.trim(), x: r.x, right: r.right }
        }),
      )
      for (const b of boxes) {
        expect(b.x, `${path}: ${b.label} の左端が画面内`).toBeGreaterThanOrEqual(-0.5)
        expect(b.right, `${path}: ${b.label} の右端が画面内`).toBeLessThanOrEqual(width + 0.5)
      }
    })
  }
})
