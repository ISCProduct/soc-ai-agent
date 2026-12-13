/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { InterviewDialog } from '@/components/company-portal/InterviewDialog'

// 面接の設定（SOCAIAGENT-911）
describe('面接設定ダイアログ', () => {
  function setup(onSubmit = jest.fn().mockResolvedValue(undefined)) {
    render(<InterviewDialog open studentLabel="学生A" defaultStage="second" onClose={jest.fn()} onSubmit={onSubmit} />)
    fireEvent.change(screen.getByLabelText(/日時/), { target: { value: '2027-01-20T10:00' } })
    return onSubmit
  }

  it('選んだツールの正規ホストでない URL は送らず、理由を出す', async () => {
    const onSubmit = setup()
    fireEvent.change(screen.getByLabelText(/面接リンク/), { target: { value: 'https://example.com/j/1' } })
    fireEvent.click(screen.getByRole('button', { name: '設定する' }))
    expect(await screen.findByText('Zoom の https の URL を入力してください')).toBeInTheDocument()
    expect(onSubmit).not.toHaveBeenCalled()
  })

  it('正しい入力なら UTC の日時とトリムした URL で送る', async () => {
    const onSubmit = setup()
    fireEvent.change(screen.getByLabelText(/面接リンク/), { target: { value: ' https://zoom.us/j/1 ' } })
    fireEvent.click(screen.getByRole('button', { name: '設定する' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalled())
    expect(onSubmit).toHaveBeenCalledWith({
      stage: 'second',
      scheduled_at: new Date('2027-01-20T10:00').toISOString(),
      meeting_provider: 'zoom',
      meeting_url: 'https://zoom.us/j/1',
    })
  })

  it('サーバーが拒否した理由をダイアログ内に出す', async () => {
    setup(jest.fn().mockRejectedValue(new Error('面接リンクは選んだツールの https の URL を入力してください')))
    fireEvent.change(screen.getByLabelText(/面接リンク/), { target: { value: 'https://zoom.us/j/1' } })
    fireEvent.click(screen.getByRole('button', { name: '設定する' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('面接リンクは選んだツールの https の URL を入力してください')
  })
})
