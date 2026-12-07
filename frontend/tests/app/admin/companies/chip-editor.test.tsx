/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { ChipEditor } from '@/app/admin/companies/[id]/edit/page-content'

describe('ChipEditor', () => {
  it('変換中の Enter ではチップを追加せず、確定後の Enter で追加する', () => {
    const onChange = jest.fn()
    render(<ChipEditor label="技術" values={[]} onChange={onChange} />)
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'ご' } })
    fireEvent.keyDown(box, { key: 'Enter', keyCode: 229 })
    expect(onChange).not.toHaveBeenCalled()

    fireEvent.change(box, { target: { value: 'Go' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith(['Go'])
  })
})
