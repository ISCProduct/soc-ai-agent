/** @jest-environment jsdom */

import { Table, TableBody } from '@mui/material'
import { render, screen, within } from '@testing-library/react'
import { ListSkeleton, TableSkeletonRows } from '@/components/common/ListSkeleton'

describe('一覧の読み込み表示', () => {
  it('指定した行数と高さで表示し、読み込み中の文言を1回伝える', () => {
    render(<ListSkeleton rows={2} rowHeight={144} label="学生を読み込み中" />)

    const status = screen.getByRole('status', { name: '学生を読み込み中' })
    expect(within(status).getByText('学生を読み込み中')).toBeInTheDocument()
    expect(status).not.toHaveAttribute('aria-busy', 'true')
    const placeholders = status.querySelectorAll('[aria-hidden="true"] > div')
    expect(placeholders).toHaveLength(2)
    placeholders.forEach((row) => expect(row).toHaveStyle({ minHeight: '144px' }))
  })

  it('外側の枠が読み込み中を伝えるときは通知を重複させない', () => {
    render(<ListSkeleton announce={false} />)

    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(screen.queryByText('読み込み中')).not.toBeInTheDocument()
  })

  it('表の列数に合わせて行を表示し、最初のセルで読み込みを伝える', () => {
    render(
      <Table>
        <TableBody>
          <TableSkeletonRows rows={2} columns={3} rowHeight={48} label="結果を読み込み中" />
        </TableBody>
      </Table>,
    )

    const rows = screen.getAllByRole('row')
    expect(rows).toHaveLength(2)
    rows.forEach((row) => {
      expect(within(row).getAllByRole('cell')).toHaveLength(3)
      expect(row).toHaveStyle({ height: '48px' })
    })
    const status = within(rows[0]).getByRole('status')
    expect(status).toHaveTextContent('結果を読み込み中')
    expect(status.closest('[aria-busy="true"]')).toBeNull()
  })
})
