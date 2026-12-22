/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import { SelectionBoard } from '@/components/company-portal/SelectionBoard'
import type { ApplicationListItem } from '@/lib/company/applications'

function item(id: number, name: string, stage?: ApplicationListItem['selection_stage']): ApplicationListItem {
  return {
    id,
    user_id: id,
    student_name: name,
    status: 'applied',
    notes: '',
    created_at: '2026-12-01T00:00:00Z',
    selection_stage: stage,
  }
}

const items = [item(1, '学生A'), item(2, '学生B', 'first'), item(3, '学生C', 'offer'), item(4, '', 'rejected')]

// 本選考の選考ボード（SOCAIAGENT-911）
describe('選考ボード', () => {
  it('応募を選考ステップの列に並べ、列は文字の見出しで示す', () => {
    render(<SelectionBoard items={items} isOwner={false} busyId={null} onMove={jest.fn()} onReject={jest.fn()} onSchedule={jest.fn()} />)

    const screening = screen.getByRole('region', { name: /書類/ })
    expect(within(screening).getByText('学生A')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: /一次面接/ })).getByText('学生B')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: /内定/ })).getByText('学生C')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: /不合格/ })).getByText('非公開の学生')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: /二次面接/ })).getByText('この段階の応募はありません')).toBeInTheDocument()
  })

  it('member には操作ボタンを出さない', () => {
    render(<SelectionBoard items={items} isOwner={false} busyId={null} onMove={jest.fn()} onReject={jest.fn()} onSchedule={jest.fn()} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('owner は次の段階へ1つだけ進められ、内定・不合格の後は操作できない', () => {
    const onMove = jest.fn()
    const onReject = jest.fn()
    const onSchedule = jest.fn()
    render(<SelectionBoard items={items} isOwner busyId={null} onMove={onMove} onReject={onReject} onSchedule={onSchedule} />)

    fireEvent.click(screen.getByRole('button', { name: '学生Bを二次面接へ進める' }))
    expect(onMove).toHaveBeenCalledWith(items[1], 'second')
    fireEvent.click(screen.getByRole('button', { name: '学生Aを不合格にする' }))
    expect(onReject).toHaveBeenCalledWith(items[0])
    fireEvent.click(screen.getByRole('button', { name: '学生Bの面接を設定する' }))
    expect(onSchedule).toHaveBeenCalledWith(items[1])

    expect(screen.queryByRole('button', { name: /学生Bを最終面接へ/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /学生C/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /非公開の学生/ })).not.toBeInTheDocument()
  })
})

it('選考が終わった応募は操作させず、文字で選考終了と示す', () => {
  const closed = { ...item(5, '学生D', 'first'), status: 'withdrawn' }
  render(<SelectionBoard items={[closed]} isOwner busyId={null} onMove={jest.fn()} onReject={jest.fn()} onSchedule={jest.fn()} />)
  expect(screen.getByText(/選考終了/)).toBeInTheDocument()
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

// SOCAIAGENT-923: カレンダーの空き時間からの日程調整
it('onAutoSchedule を渡したときだけ「日程を調整」を出し、押した応募を渡す', () => {
  const onAutoSchedule = jest.fn()
  const { rerender } = render(<SelectionBoard items={items} isOwner busyId={null} onMove={jest.fn()} onReject={jest.fn()} onSchedule={jest.fn()} />)
  expect(screen.queryByRole('button', { name: '学生Bの面接の日程をカレンダーから調整する' })).not.toBeInTheDocument()
  rerender(<SelectionBoard items={items} isOwner busyId={null} onMove={jest.fn()} onReject={jest.fn()} onSchedule={jest.fn()} onAutoSchedule={onAutoSchedule} />)
  fireEvent.click(screen.getByRole('button', { name: '学生Bの面接の日程をカレンダーから調整する' }))
  expect(onAutoSchedule).toHaveBeenCalledWith(expect.objectContaining({ id: 2 }))
})
