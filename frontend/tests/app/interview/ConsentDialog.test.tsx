/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import ConsentDialog from '@/app/interview/components/ConsentDialog'

jest.mock('@/components/interview/VideoRetentionNote', () => ({
  useVideoRetentionSentence: () => '録画は30日で消えます。',
}))

describe('ConsentDialog', () => {
  it('プライバシーポリシーを別タブのリンクとして出す', () => {
    render(
      <ConsentDialog
        open
        consentGiven={false}
        onConsentChange={jest.fn()}
        onClose={jest.fn()}
        onConfirm={jest.fn()}
      />,
    )
    const link = screen.getByRole('link', { name: 'プライバシーポリシー' })
    expect(link).toHaveAttribute('href', '/privacy')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link.getAttribute('rel')).toContain('noopener')
  })
})
