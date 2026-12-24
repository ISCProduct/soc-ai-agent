/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import PrivacyPage from '@/app/privacy/page'

// Google OAuth の審査（calendar.events などの機密スコープ）は、プライバシーポリシーに
// Google のユーザーデータの扱いと Limited Use の遵守の宣言があることを前提にする。消すと審査に通らない。
it('Google のユーザーデータの節と Limited Use の遵守の宣言、ポリシーへのリンクを載せる', async () => {
  render(await PrivacyPage())

  expect(screen.getByRole('heading', { level: 2, name: /Google のユーザーデータの取り扱い/ })).toBeInTheDocument()
  expect(screen.getByText(/Limited Use（利用の制限）の要件を含む/)).toBeInTheDocument()
  expect(screen.getByText(/including the Limited Use requirements/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Google API Services User Data Policy' })).toHaveAttribute(
    'href',
    'https://developers.google.com/terms/api-services-user-data-policy',
  )
})
