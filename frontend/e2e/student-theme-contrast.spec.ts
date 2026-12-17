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
