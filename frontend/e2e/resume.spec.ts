import { readFileSync } from 'fs'
import { join } from 'path'
import { test, expect } from '@playwright/test'
import { setupAuth, TEST_USER } from './fixtures/auth'

test.describe('職務経歴書レビューフロー', () => {
  test.beforeEach(async ({ page }) => {
    await setupAuth(page, TEST_USER)

    await page.route('**/api/user/weight-scores*', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ weight_scores: [] }),
      })
    })
  })

  test('職務経歴書ページが表示される', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 })
    await page.route('**/api/companies?*', (route) => route.fulfill({ json: { companies: [] } }))
    await page.goto('/resume')
    const pageHeading = page.getByRole('heading', { level: 1, name: '履歴書・ES のレビュー' })
    await expect(pageHeading).toBeVisible({ timeout: 8000 })
    // 入力の流れ（書類 → 応募先 → 結果）が見え、書類が無いうちは開始できない
    const sectionHeading = page.getByRole('heading', { level: 2, name: /レビューする書類/ })
    await expect(sectionHeading).toBeVisible()
    await expect(page.getByRole('button', { name: 'レビューを始める' })).toBeDisabled()
    await expect(pageHeading).toHaveCSS('font-size', '28px')
    await expect(sectionHeading).toHaveCSS('font-size', '22px')
    await expect(page.getByRole('button', { name: 'URL から読み込む' })).toHaveCSS('font-size', '16px')
    await expect(page.getByRole('button', { name: '職種だけで見る' })).toHaveCSS('font-size', '16px')
    await page.getByRole('textbox', { name: '応募企業名を検索' }).fill('テスト企業')
    await expect(page.getByRole('button', { name: 'Web から探す' })).toHaveCSS('font-size', '16px')
  })

  test('選んだ企業の募集職種を選ぶと補足が表示され、企業を外すと消える', async ({ page }) => {
    const description = 'Web サービスの設計と開発を担当します。'.repeat(12)
    await page.route('**/api/companies?name=*', (route) =>
      route.fulfill({ json: { companies: [{ id: 42, name: 'テスト企業' }] } }),
    )
    await page.route('**/api/companies/42/job-positions', (route) =>
      route.fulfill({ json: { positions: [{ title: 'エンジニア', description }] } }),
    )

    await page.goto('/resume')
    const company = page.getByRole('textbox', { name: '応募企業名を検索' })
    await company.fill('テスト企業')
    await page.getByRole('radio', { name: /テスト企業/ }).click()
    const job = page.getByRole('combobox', { name: '応募職種' })
    await page.getByRole('button', { name: '募集職種を表示' }).click()
    await page.getByRole('option', { name: 'エンジニア' }).click()
    await expect(job).toHaveValue('エンジニア')
    await expect(job).toHaveAccessibleDescription(description)

    // 入力の次に進むと、キーボードでも説明の全文を確認できる。
    await job.press('Tab')
    await expect(page.getByRole('tooltip')).toHaveText(description)

    await page.getByRole('radio', { name: '職種だけで見る' }).click()
    await expect(page.getByRole('textbox', { name: '応募職種' })).toHaveValue('')
    await expect(page.getByText(description, { exact: true })).toHaveCount(0)
  })

  test('PDFアップロードからレビュー完了まで', async ({ page }) => {
    await page.setViewportSize({ width: 900, height: 800 })
    await page.route('**/api/resume/annotated*', async (route) => {
      await route.fulfill({ status: 404 })
    })

    await page.route('**/api/resume/upload', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          document: { id: 42, status: 'uploaded' },
          message: 'uploaded',
        }),
      })
    })

    const reviewBody = JSON.stringify({
      review: { id: 1, score: 78, summary: '全体的にバランスの取れた経歴書です。' },
      items: [
        { id: 1, page_number: 1, severity: 'info', message: '具体的な数値を追加すると改善されます', suggestion: '売上10%増などの数値を記載してください', quote: '売上を伸ばしました', rewrite: '店舗売上を前年比10%伸ばしました' },
        { id: 2, page_number: 2, severity: 'warning', message: '成果の記述が不足しています', suggestion: '担当プロジェクトの成果を追記してください', quote: '開発を担当しました', rewrite: '3名でWebの機能開発を1年担当しました' },
      ],
      annotated_available: false,
    })

    await page.route('**/api/resume/review/stream*', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body: [
          `data: ${JSON.stringify({ type: 'chunk', text: 'レビュー結果：' })}`,
          `data: ${JSON.stringify({ type: 'chunk', text: '全体的にバランスの取れた内容です。' })}`,
          `data: ${JSON.stringify({ type: 'complete', ...JSON.parse(reviewBody), annotated_available: false })}`,
        ].join('\n') + '\n',
      })
    })

    await page.goto('/resume')
    await expect(page.getByRole('heading', { name: '履歴書・ES のレビュー' })).toBeVisible({ timeout: 8000 })

    // ファイルを選ぶと、そのまま読み込まれる
    await page.locator('input[type=file]').setInputFiles({ name: '履歴書.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') })
    await expect(page.getByText('読み込めました')).toBeVisible()
    await expect(page.getByRole('button', { name: '変更する' })).toHaveCSS('font-size', '14px')

    // #570以降: 企業は候補選択必須。企業を決めないときは「職種だけで見る」で一般レビューする
    const startBtn = page.getByRole('button', { name: 'レビューを始める' })
    await expect(startBtn).toBeDisabled()
    await page.getByRole('radio', { name: '職種だけで見る' }).click()
    await page.getByLabel(/応募職種/).fill('エンジニア')
    await expect(startBtn).toBeEnabled()
    await startBtn.click()

    // 結果: 書類の強調と、番号つきの指摘。選んだ指摘に書き換え案がAIの提案として出る
    await expect(page.getByRole('heading', { name: 'レビュー結果' })).toBeVisible({ timeout: 10000 })
    const findingsFilter = page.getByRole('group', { name: '重要度で絞り込む' })
    await expect(findingsFilter.getByRole('button', { name: 'すべて 2' })).toBeInViewport()
    expect((await findingsFilter.boundingBox())?.width).toBeGreaterThan(180)
    await expect(page.getByText('全体的にバランスの取れた経歴書です。')).toBeVisible()
    await expect(page.getByText('3名でWebの機能開発を1年担当しました').or(page.getByText('店舗売上を前年比10%伸ばしました'))).toBeVisible()
    await page.setViewportSize({ width: 375, height: 800 })
    const guidance = page.getByText(/事実と違う内容になっていないか/)
    await expect(guidance).toBeVisible()
    await expect(guidance).toHaveCSS('font-size', '14px')
    await expect(guidance).toHaveCSS('line-height', '21px')
    const suggestion = page.getByText(/売上10%増などの数値を記載してください|担当プロジェクトの成果を追記してください/)
    await expect(suggestion).toHaveCSS('line-height', '25.6px')
    await expect(page.getByText('全体的にバランスの取れた経歴書です。')).toHaveCSS('font-size', '16px')
    await expect.poll(() => page.evaluate(() =>
      document.documentElement.scrollWidth - document.documentElement.clientWidth
    )).toBe(0)

    await page.getByRole('radio', { name: '書類', exact: true }).click()
    const pageFindingCount = page.getByText(/このページの指摘 \d+件/)
    await expect(pageFindingCount).toBeVisible()
    expect(await pageFindingCount.evaluate((count) =>
      count.getBoundingClientRect().right <= (count.parentElement?.getBoundingClientRect().right ?? 0)
    )).toBe(true)
    const documentFinding = page.getByRole('button', { name: /具体的な数値を追加すると改善されます|成果の記述が不足しています/ })
      .getByText(/具体的な数値を追加すると改善されます|成果の記述が不足しています/)
    await expect(documentFinding).toHaveCSS('line-height', '25.6px')
  })

  for (const width of [1440, 1024, 768, 375]) {
    test(`実際の書類（PDF）の指摘を ${width}px 幅で選べる`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 })
      const pdf = readFileSync(join(__dirname, 'fixtures', 'sample-resume.pdf'))
      await page.route('**/api/resume/document*', (route) =>
        route.fulfill({ status: 200, contentType: 'application/pdf', body: pdf }),
      )
      await page.route('**/api/resume/annotated*', (route) => route.fulfill({ status: 404 }))
      await page.route('**/api/resume/upload', (route) =>
        route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ document: { id: 42 } }) }),
      )
      // bbox は OCR と同じ、150dpi の画素（左上が原点）。ページの大きさ 1240x1755 に対する位置
      const item = {"id": 1, "page_number": 1, "severity": "critical", "message": "何を・どれくらい・どう取り組んだかが読み取れません。", "quote": "学生時代はいろいろな活動を頑張りました。", "rewrite": "学園祭の実行委員として【担当した役割】を担い、【数字で表せる成果】を出しました。", "bbox": "{\"bbox\": [125.00000000000001, 433.33333333333337, 625.0, 463.33332061767584], \"page_width\": 1240, \"page_height\": 1755}"}
      const nearby = {
        ...item, id: 2, quote: '隣の短い原文', message: '短い指摘',
        bbox: JSON.stringify({ bbox: [648, 440, 652, 444], page_width: 1240, page_height: 1755 }),
      }
      await page.route('**/api/resume/review/stream*', (route) =>
        route.fulfill({
          status: 200,
          contentType: 'text/event-stream',
          body: [
            `data: ${JSON.stringify({ type: 'chunk', text: 'レポート' })}`,
            `data: ${JSON.stringify({ type: 'complete', review: { id: 1, score: 62, summary: '改善の余地があります。' }, items: [item, nearby], annotated_available: false })}`,
          ].join('\n') + '\n',
        }),
      )

      await page.goto('/resume')
      await page.waitForLoadState('networkidle')
      await page.locator('input[type=file]').setInputFiles({ name: '履歴書.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') })
      await expect(page.getByText('読み込めました')).toBeVisible()
      await page.getByRole('radio', { name: '職種だけで見る' }).click()
      await page.getByLabel(/応募職種/).fill('エンジニア')
      await page.getByRole('button', { name: 'レビューを始める' }).click()

      if (width <= 768) await page.getByRole('radio', { name: '書類', exact: true }).click()

      // PDF.js が書類のページを描く（原文を並べた代わりの表示ではない）
      const canvas = page.locator('canvas').first()
      await expect(canvas).toBeVisible({ timeout: 20000 })
      await expect(page.getByText(/実際の書類のレイアウトとは異なります/)).toHaveCount(0)

      // 強調は、ページの大きさに対する割合の位置に重なる（x0=125/1240、y0=433/1755）
      const highlight = page.getByRole('button', { name: /指摘1を選ぶ/ })
      await expect(highlight).toBeVisible()
      const c = (await canvas.boundingBox())!
      const h = (await highlight.boundingBox())!
      expect((h.x - c.x) / c.width).toBeCloseTo(125 / 1240, 1)
      expect((h.y - c.y) / c.height).toBeCloseTo(433 / 1755, 1)

      const small = page.getByRole('button', { name: /指摘2を選ぶ/ })
      await small.evaluate((element) => element.scrollIntoView({ block: 'center' }))
      const bounds = (await small.boundingBox())!
      const center = { x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 }

      // 狭い強調はそのまま。縦横とも中心から21px離れた場所を実際にクリックできる。
      expect(bounds.width).toBeLessThan(5)
      expect(bounds.height).toBeLessThan(5)
      await page.mouse.click(center.x + 21, center.y + 21)
      await expect(small).toHaveAttribute('aria-pressed', 'true')

      // 小さいボタンの拡張領域が大きい強調に重なっていても、押した原文を選ぶ。
      const wide = (await highlight.boundingBox())!
      const currentSmall = (await small.boundingBox())!
      const smallX = currentSmall.x + currentSmall.width / 2
      const smallY = currentSmall.y + currentSmall.height / 2
      const overlapX = wide.x + wide.width - 2
      const overlapY = wide.y + wide.height / 2
      expect(Math.abs(smallX - overlapX)).toBeLessThan(22)
      expect(Math.abs(smallY - overlapY)).toBeLessThan(22)
      await page.mouse.click(overlapX, overlapY)
      await expect(highlight).toHaveAttribute('aria-pressed', 'true')
      // 1px 未満の強調も、実際にポインターが届く座標から操作する。
      const smallAfterSelect = (await small.boundingBox())!
      await page.mouse.click(smallAfterSelect.x + smallAfterSelect.width / 2, smallAfterSelect.y + smallAfterSelect.height / 2)
      await expect(small).toHaveAttribute('aria-pressed', 'true')

      await highlight.focus()
      await page.keyboard.press('Enter')
      await expect(highlight).toHaveAttribute('aria-pressed', 'true')
    })
  }
})
