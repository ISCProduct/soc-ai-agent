/**
 * @jest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react'
import { useCopyFeedback } from '@/app/interview/hooks/useCopyFeedback'

describe('useCopyFeedback', () => {
  const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  const writeText = jest.fn<Promise<void>, [string]>()

  beforeEach(() => {
    jest.useFakeTimers()
    writeText.mockReset()
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  })

  afterEach(() => {
    jest.useRealTimers()
    if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
    else Reflect.deleteProperty(navigator, 'clipboard')
  })

  it('コピー済みの候補は2秒で元に戻る', async () => {
    writeText.mockResolvedValue(undefined)
    const { result } = renderHook(useCopyFeedback)

    await act(async () => { await result.current.handleCopy('結論から言うと', 0) })

    expect(writeText).toHaveBeenCalledWith('結論から言うと')
    expect(result.current.copiedIdx).toBe(0)
    expect(result.current.copyError).toBe(false)
    act(() => jest.advanceTimersByTime(1999))
    expect(result.current.copiedIdx).toBe(0)
    act(() => jest.advanceTimersByTime(1))
    expect(result.current.copiedIdx).toBeNull()
  })

  it('コピーが拒否されたときは警告を4秒間表示する', async () => {
    writeText.mockRejectedValue(new Error('Clipboard access denied'))
    const { result } = renderHook(useCopyFeedback)

    await act(async () => { await result.current.handleCopy('結論から言うと', 0) })

    expect(result.current.copiedIdx).toBeNull()
    expect(result.current.copyError).toBe(true)
    act(() => jest.advanceTimersByTime(3999))
    expect(result.current.copyError).toBe(true)
    act(() => jest.advanceTimersByTime(1))
    expect(result.current.copyError).toBe(false)
  })
})
