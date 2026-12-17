/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { ResumeTargetCard } from '@/app/resume/components/ResumeTargetCard'

const noop = () => {}

function renderCard(
  companyQuery: string,
  onSearchCompanies: (includeWebSearch: boolean) => void = noop,
  overrides: Partial<ComponentProps<typeof ResumeTargetCard>> = {},
) {
  return render(
    <ResumeTargetCard
      mode="company"
      onModeChange={noop}
      companyQuery={companyQuery}
      onCompanyQueryChange={noop}
      companyName=""
      companyValidated={false}
      companySearchLoading={false}
      companySearchError=""
      selectedCompanyMeta={null}
      companyCandidates={[]}
      onSearchCompanies={onSearchCompanies}
      onSelectCompany={noop}
      jobTitle=""
      onJobTitleChange={noop}
      candidateType="new_grad"
      onCandidateTypeChange={noop}
      {...overrides}
    />,
  )
}

describe('ResumeTargetCard', () => {
  // 掲載企業で見つからなかったとき（候補0件）に、Web 検索へ進む入口が消えると、未登録の企業を選べない
  it('企業名を入力していて候補が0件でも「Web から探す」を出す', () => {
    renderCard('未登録の会社')
    expect(screen.getByRole('button', { name: 'Web から探す' })).toBeInTheDocument()
  })

  it('何も入力していないうちは、職種だけで見る案内を出す', () => {
    renderCard('')
    expect(screen.queryByRole('button', { name: 'Web から探す' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '職種だけで見る' })).toBeInTheDocument()
  })

  it('変換中の Enter では検索せず、確定後の Enter で検索する', () => {
    jest.useFakeTimers()
    const onSearchCompanies = jest.fn()
    renderCard('とよた', onSearchCompanies)
    const box = screen.getByRole('textbox', { name: '応募企業名を検索' })

    fireEvent.keyDown(box, { key: 'Enter', keyCode: 229 })
    expect(onSearchCompanies).not.toHaveBeenCalled()

    fireEvent.keyDown(box, { key: 'Enter' })
    expect(onSearchCompanies).toHaveBeenCalledTimes(1)
    expect(onSearchCompanies).toHaveBeenCalledWith(false)
    jest.useRealTimers()
  })

  describe('選択した企業の応募職種', () => {
    const company = { name: 'テスト企業', source: 'db', company_id: 42 }
    const description = 'Webサービスの設計、開発、運用を担当します。'.repeat(15)
    const originalFetch = globalThis.fetch
    let fetchPositions: jest.Mock

    beforeEach(() => {
      fetchPositions = jest.fn().mockResolvedValue({
        ok: true,
        json: async () => ({
          data: {
            positions: [
              { title: 'エンジニア', description },
              { title: '営業', description: ' ' },
              { title: '総務' },
            ],
          },
        }),
      })
      globalThis.fetch = fetchPositions
    })

    afterEach(() => {
      globalThis.fetch = originalFetch
    })

    it('一致する職種の説明を入力欄に関連付け、ツールチップに全文を表示する', async () => {
      renderCard(company.name, noop, { companyValidated: true, selectedCompanyMeta: company, jobTitle: 'エンジニア' })

      const field = screen.getByRole('combobox', { name: '応募職種' })
      const helper = await screen.findByText(description)
      expect(field).toHaveAccessibleDescription(description)
      expect(helper).toHaveStyle({ WebkitLineClamp: '2' })
      fireEvent.mouseOver(helper)
      expect(await screen.findByRole('tooltip')).toHaveTextContent(description)
      expect(fetchPositions).toHaveBeenCalledWith('/api/companies/42/job-positions', expect.objectContaining({ signal: expect.any(AbortSignal) }))
    })

    it.each(['エンジニア補佐', '営業', '総務'])('「%s」に出せる説明が無い場合は補足を表示しない', async (jobTitle) => {
      renderCard(company.name, noop, { companyValidated: true, selectedCompanyMeta: company, jobTitle })
      const field = screen.getByRole('combobox', { name: '応募職種' })
      await waitFor(() => expect(field).not.toHaveAttribute('aria-busy', 'true'))
      expect(field).not.toHaveAccessibleDescription()
    })

    it('求人取得に失敗したときは失敗を伝え、職種は入力できる', async () => {
      fetchPositions.mockResolvedValueOnce({ ok: false })
      renderCard(company.name, noop, { companyValidated: true, selectedCompanyMeta: company })
      expect(await screen.findByText('募集職種を取得できませんでした。応募職種は入力できます。')).toBeVisible()
      expect(screen.getByRole('combobox', { name: '応募職種' })).toBeEnabled()
    })

    it('募集職種が空の企業では説明を表示せず、職種は入力できる', async () => {
      fetchPositions.mockResolvedValueOnce({ ok: true, json: async () => ({ positions: null }) })
      renderCard(company.name, noop, { companyValidated: true, selectedCompanyMeta: company })
      const field = screen.getByRole('combobox', { name: '応募職種' })
      await waitFor(() => expect(field).not.toHaveAttribute('aria-busy', 'true'))
      expect(field).toBeEnabled()
      expect(field).not.toHaveAccessibleDescription()
    })
  })
})
