/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import { InterviewCapacityOrgs } from '@/app/admin/costs/interview-capacity-orgs'

// SOCAIAGENT-823: 管理画面の「面接 同時数」に学校別の現在数を出す。
describe('InterviewCapacityOrgs', () => {
  it('学校名と現在数を出し、学校上限があれば n / 上限、満員は強調する', () => {
    render(
      <InterviewCapacityOrgs
        orgs={[
          { organization_id: 1, organization_name: 'テスト学園', active: 2 },
          { organization_id: 2, organization_name: '', active: 1 },
        ]}
        orgLimit={2}
      />,
    )
    expect(screen.getByText('テスト学園')).toBeInTheDocument()
    expect(screen.getByText('2 / 2（満員）')).toBeInTheDocument()
    expect(screen.getByText('組織ID 2')).toBeInTheDocument()
    expect(screen.getByText('1 / 2')).toBeInTheDocument()
  })

  it('学校上限なし(0)では現在数だけ出す', () => {
    render(
      <InterviewCapacityOrgs orgs={[{ organization_id: 1, organization_name: 'A校', active: 3 }]} orgLimit={0} />,
    )
    expect(screen.getByText('3')).toBeInTheDocument()
  })

  it.each([[undefined], [[]]])('学校別が空（%p）なら何も出さない', (orgs) => {
    const { container } = render(<InterviewCapacityOrgs orgs={orgs} orgLimit={2} />)
    expect(container.firstChild).toBeNull()
  })
})
