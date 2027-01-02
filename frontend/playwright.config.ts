import { defineConfig, devices } from '@playwright/test';

/** スマホ・タブレットのプロジェクトで回す spec（SOCAIAGENT-593） */
const MOBILE_SMOKE = ['mobile-smoke.spec.ts']

export default defineConfig({
  testDir: './e2e',
  // 新規作成したテストのみ実行（既存デバッグ用スペックを除外）
  testMatch: [
    'auth.spec.ts',
    'chat.spec.ts',
    'chat-critical-flow.spec.ts',
    'chat-history-loading.spec.ts',
    'chat-voice-input.spec.ts',
    'chat-mobile-progress.spec.ts',
    'resume.spec.ts',
    'resume-reminder.spec.ts',
    'teacher-guidance-home.spec.ts',
    'student-theme-contrast.spec.ts',
    'list-loading-empty.spec.ts',
    'home-next-actions.spec.ts',
    'home-consult.spec.ts',
    'chat-ui-states.spec.ts',
    'correlation-explorer.spec.ts',
    'assessments.spec.ts',
    'ability-assessments.spec.ts',
    'schedule.spec.ts',
    'admin.spec.ts',
    'public-pages.spec.ts',
    'company-password-reset.spec.ts',
    'admin-company-users.spec.ts',
    'student-insights.spec.ts',
    'company-provenance.spec.ts',
    'request-id.spec.ts',
    'responsive-layout.spec.ts',
    'profile-layout.spec.ts',
    'tap-targets.spec.ts',
    // 企業ポータルの業務フロー（求人・応募・スカウト・学生検索。SOCAIAGENT-591）
    'company-portal-flows.spec.ts',
    // AI 面接の本編フロー（開始→Q&A→提出→レポート。SOCAIAGENT-592）
    'interview-flow.spec.ts',
    // 企業の掲載申請（投稿→審査→公開・却下）と新しい学生のオンボーディング（SOCAIAGENT-594）
    'entry-onboarding.spec.ts',
  ],
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  workers: process.env.CI ? 2 : 1,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: 'http://localhost:3000',
    trace: 'on-first-retry',
    screenshot: 'only-on-failure',
    actionTimeout: 10000,
    navigationTimeout: 15000,
  },

  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
    // スマホ・タブレットの端末の大きさで、学生の主な画面のスモークだけを回す（SOCAIAGENT-593）。
    // 展示会の運用はスマホが中心だが、各 spec が setViewportSize で個別に幅を変えていて、端末としての確認が無かった。
    // 上の testMatch（デスクトップで回す spec）には入れず、ここでだけ回す。
    // iPhone・iPad の端末設定は既定で WebKit を使うが、CI は Chromium だけを入れている
    // （test.yml の `npx playwright install chromium`）。ブラウザは Chromium のまま、画面の大きさ・タッチ・UA だけをまねる。
    {
      name: 'mobile-pixel5',
      testMatch: MOBILE_SMOKE,
      use: { ...devices['Pixel 5'] },
    },
    {
      name: 'mobile-iphone',
      testMatch: MOBILE_SMOKE,
      use: { ...devices['iPhone 13'], browserName: 'chromium' },
    },
    {
      name: 'tablet-ipad',
      testMatch: MOBILE_SMOKE,
      use: { ...devices['iPad (gen 7)'], browserName: 'chromium' },
    },
  ],

  webServer: {
    command: process.env.CI
      ? 'npm run build && npm start'
      : 'npm run dev',
    url: 'http://localhost:3000',
    reuseExistingServer: !process.env.CI,
    timeout: 180000,
    env: {
      PORT: '3000',
      NEXT_PUBLIC_BACKEND_URL: 'http://localhost:3000',
      // サーバー側の転送先を自分自身にすると、モック漏れのAPIが Route Handler を再帰的に呼び続けて
      // ポートを使い切り、後続テストの goto まで落ちる。誰も待ち受けないポートで即失敗させる。
      BACKEND_URL: 'http://127.0.0.1:9',
      E2E_MOCK_AUTH: 'true',
    },
  },
});
