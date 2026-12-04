/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { ResumeTargetCard } from '@/app/resume/components/ResumeTargetCard'

const noop = () => {}

function renderCard(companyQuery: string, onSearchCompanies: (includeWebSearch: boolean) => void = noop) {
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
})
