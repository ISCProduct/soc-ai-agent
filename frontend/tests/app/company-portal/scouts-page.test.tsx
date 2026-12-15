/**
 * @jest-environment jsdom
 */
import { render, screen, waitFor } from '@testing-library/react'
import CompanyPortalScoutsPage from '@/app/company-portal/scouts/page'

const replace = jest.fn()

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace, push: jest.fn() }),
}))

describe('旧スカウト画面の転送（SOCAIAGENT-918）', () => {
  beforeEach(() => {
    replace.mockClear()
  })

  it('開くと送信履歴タブへ移動する', async () => {
    render(<CompanyPortalScoutsPage />)

    expect(screen.getByText('送信履歴へ移動中')).toBeInTheDocument()
    await waitFor(() => {
      expect(replace).toHaveBeenCalledWith('/company-portal/students?tab=history')
    })
  })
})
