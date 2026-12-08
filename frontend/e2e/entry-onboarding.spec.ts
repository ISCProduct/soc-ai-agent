import { test, expect, type Page } from '@playwright/test'
import { setupAuth, TEST_ADMIN, TEST_USER } from './fixtures/auth'

/**
 * 企業の掲載申請（投稿 → 管理画面の審査 → 公開・却下）と、新しい学生のオンボーディングの E2E（SOCAIAGENT-594）。
 *
 * CI にはバックエンドが無いので、API はここでモックする。
 * 掲載申請で送った求人は「審査中（draft）」で作られ、管理画面の求人の画面で承認（publish）か却下（reject）する。
 * 状態の変わり方（承認で公開・却下で却下）はモックの側で再現し、画面がその結果を正しく出すことを確かめる。
 */

// 未モックの API は空の応答ですぐ返す（Backend 不在の CI でハングさせない）
async function stubRest(page: Page) {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/auth/session') return route.continue()
    return route.request().method() === 'GET'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: '{}' })
      : route.fulfill({ status: 204, body: '' })
  })
}

test.describe('企業の掲載申請', () => {
  test('ログインせずに企業情報と募集職種を送ると、審査の案内が出る（自動では公開しない）', async ({ page }) => {
    await page.context().clearCookies()
    await stubRest(page)
    let posted: Record<string, unknown> | null = null
    await page.route('**/api/company-entry', async (route) => {
      posted = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ email_queued: true }) })
    })

    await page.goto('/company-entry')
    await page.getByRole('textbox', { name: /^担当者メールアドレス/ }).fill('hr@example.com')
    await page.getByRole('textbox', { name: /^企業名/ }).fill('E2E掲載株式会社')
    await page.getByRole('textbox', { name: /^職種名/ }).first().fill('バックエンドエンジニア')

    // 同意しないと送れない
    await page.getByRole('button', { name: /送信/ }).click()
    await expect(page.getByText('個人情報の取り扱いへの同意が必要です')).toBeVisible()
    expect(posted).toBeNull()

    await page.getByRole('checkbox', { name: /同意し/ }).check()
    await page.getByRole('button', { name: /送信/ }).click()

    await expect(page.getByRole('heading', { level: 1, name: '送信が完了しました' })).toBeVisible({ timeout: 15000 })
    await expect(page.getByText('公開は審査完了後です（自動公開ではありません）', { exact: false })).toBeVisible()
    expect(posted).toMatchObject({
      name: 'E2E掲載株式会社',
      contact_email: 'hr@example.com',
      privacy_consent: true,
      job_positions: [expect.objectContaining({ title: 'バックエンドエンジニア' })],
    })
  })

  test('送信に失敗したら、応答のエラーの文言を出し、フォームに留まる', async ({ page }) => {
    await page.context().clearCookies()
    await stubRest(page)
    await page.route('**/api/company-entry', (route) =>
      route.fulfill({ status: 429, contentType: 'application/json', body: JSON.stringify({ error: '送信回数の上限に達しました。時間をおいてお試しください。' }) }),
    )
    await page.goto('/company-entry')
    await page.getByRole('textbox', { name: /^担当者メールアドレス/ }).fill('hr@example.com')
    await page.getByRole('textbox', { name: /^企業名/ }).fill('E2E掲載株式会社')
    await page.getByRole('checkbox', { name: /同意し/ }).check()
    await page.getByRole('button', { name: /送信/ }).click()
    await expect(page.getByText('送信回数の上限に達しました。時間をおいてお試しください。')).toBeVisible()
    await expect(page.getByRole('heading', { level: 1, name: '送信が完了しました' })).toHaveCount(0)
  })
})

test.describe('管理画面での掲載申請の審査', () => {
  type Position = { id: number; company_id: number; title: string; data_status: string; company: { id: number; name: string; data_status: string } }

  async function mockJobPositions(page: Page, positions: Position[]) {
    const calls: string[] = []
    await page.route('**/api/admin/me/school-access*', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ restricted: false, schools: [] }) }),
    )
    await page.route(/\/api\/admin\/job-positions(\/\d+\/(publish|reject))?(\?.*)?$/, async (route) => {
      const url = new URL(route.request().url())
      const m = url.pathname.match(/\/api\/admin\/job-positions\/(\d+)\/(publish|reject)$/)
      if (m) {
        calls.push(`${route.request().method()} ${url.pathname}`)
        const p = positions.find((x) => x.id === Number(m[1]))!
        p.data_status = m[2] === 'publish' ? 'published' : 'rejected'
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(p) })
      }
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ positions }) })
    })
    return calls
  }

  test.beforeEach(async ({ page }) => {
    await stubRest(page)
    await setupAuth(page, TEST_ADMIN)
  })

  test('審査中の求人を承認すると公開になり、却下すると却下になる', async ({ page }) => {
    const calls = await mockJobPositions(page, [
      { id: 11, company_id: 5, title: '承認する求人', data_status: 'draft', company: { id: 5, name: '公開済み株式会社', data_status: 'published' } },
      { id: 12, company_id: 5, title: '却下する求人', data_status: 'draft', company: { id: 5, name: '公開済み株式会社', data_status: 'published' } },
    ])
    await page.goto('/admin/job-positions')

    const approveRow = page.locator('div').filter({ hasText: /^.*承認する求人/ }).filter({ has: page.getByRole('button', { name: '承認' }) }).last()
    await expect(approveRow).toBeVisible({ timeout: 20000 })
    await approveRow.getByRole('button', { name: '承認' }).click()
    await expect.poll(() => calls).toContain('PATCH /api/admin/job-positions/11/publish')

    const rejectRow = page.locator('div').filter({ hasText: /^.*却下する求人/ }).filter({ has: page.getByRole('button', { name: '却下' }) }).last()
    await rejectRow.getByRole('button', { name: '却下' }).click()
    await expect.poll(() => calls).toContain('PATCH /api/admin/job-positions/12/reject')

    // 取り直した一覧で、状態の札が変わり、公開・却下になった求人には操作が残らない（却下は「承認」だけ残る）。
    // 画面の上の絞り込みの札（「却下」など）もボタンなので、求人の行の操作のボタン（MUI の Button）だけを数える
    await expect(page.getByText('● 公開').first()).toBeVisible()
    await expect(page.getByText('× 却下').first()).toBeVisible()
    const actionButton = (name: string) => page.locator('button.MuiButton-root').filter({ hasText: new RegExp(`^${name}$`) })
    await expect(actionButton('却下')).toHaveCount(0)
    await expect(actionButton('承認')).toHaveCount(1)
  })

  test('企業がまだ公開されていない求人は、確認してから承認する', async ({ page }) => {
    const calls = await mockJobPositions(page, [
      { id: 21, company_id: 6, title: '未公開企業の求人', data_status: 'draft', company: { id: 6, name: '審査中株式会社', data_status: 'draft' } },
    ])
    await page.goto('/admin/job-positions')
    await expect(page.getByText('企業未公開')).toBeVisible({ timeout: 20000 })

    await page.getByRole('button', { name: '承認' }).click()
    const dialog = page.getByRole('dialog', { name: '未公開企業の求人を承認' })
    await expect(dialog).toContainText('求人だけ承認しても学生には表示されません')
    expect(calls).toEqual([])

    await dialog.getByRole('button', { name: '承認する' }).click()
    await expect.poll(() => calls).toEqual(['PATCH /api/admin/job-positions/21/publish'])
  })
})

test.describe('新しい学生のオンボーディング', () => {
  async function mockProgress(page: Page, { recommendations, interviews }: { recommendations: number; interviews: number }) {
    await page.route('**/api/chat/recommendations*', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ recommendations: Array.from({ length: recommendations }, (_, i) => ({ company_id: i + 1 })) }) }),
    )
    await page.route('**/api/bff/interviews?*', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ sessions: [], total: interviews }) }),
    )
  }

  /** ステップのカード（題名を含むもの） */
  const stepCard = (page: Page, title: string) => page.locator('.MuiCard-root').filter({ hasText: title })

  test.beforeEach(async ({ page }) => {
    await stubRest(page)
    await setupAuth(page, TEST_USER)
  })

  test('まだ何もしていなければ、どのステップも完了にせず、自己分析チャットから始めるよう促す', async ({ page }) => {
    await mockProgress(page, { recommendations: 0, interviews: 0 })
    await page.goto('/onboarding')
    await expect(page.getByRole('heading', { level: 1, name: 'ようこそ！まずはここから始めましょう' })).toBeVisible({ timeout: 20000 })
    await expect(page.getByText('完了', { exact: true })).toHaveCount(0)
    // 最初のステップがいまのステップ（ステッパーの1つ目が active）
    await expect(page.locator('.MuiStepLabel-label.Mui-active')).toHaveText('自己分析チャット')
  })

  test('チャット・マッチング結果・面接練習がそろうと、3つとも完了になる', async ({ page }) => {
    await page.addInitScript(() => window.localStorage.setItem('currentSessionId', 'e2e-session'))
    await mockProgress(page, { recommendations: 1, interviews: 1 })
    await page.goto('/onboarding')
    for (const title of ['自己分析チャット', '企業マッチング', '面接練習']) {
      await expect(stepCard(page, title).getByText('完了', { exact: true })).toBeVisible({ timeout: 20000 })
      await expect(stepCard(page, title).getByRole('button', { name: 'もう一度' })).toBeVisible()
    }
  })

  test('チャットだけでは企業マッチングを完了にしない（マッチング結果が要る）', async ({ page }) => {
    await page.addInitScript(() => window.localStorage.setItem('currentSessionId', 'e2e-session'))
    await mockProgress(page, { recommendations: 0, interviews: 0 })
    await page.goto('/onboarding')
    await expect(stepCard(page, '自己分析チャット').getByText('完了', { exact: true })).toBeVisible({ timeout: 20000 })
    await expect(stepCard(page, '企業マッチング').getByText('完了', { exact: true })).toHaveCount(0)
    await expect(page.locator('.MuiStepLabel-label.Mui-active')).toHaveText('企業マッチング')
  })

  test('「スキップしてチャット画面へ」で、オンボーディングを済ませた印を残してホームへ進む', async ({ page }) => {
    await mockProgress(page, { recommendations: 0, interviews: 0 })
    await page.goto('/onboarding')
    await page.getByRole('button', { name: 'スキップしてチャット画面へ' }).click()
    await expect(page).toHaveURL((url) => url.pathname === '/', { timeout: 20000 })
    expect(await page.evaluate(() => window.localStorage.getItem('onboarding_completed'))).toBe('true')
  })
})
