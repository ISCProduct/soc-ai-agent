import { useState } from 'react'

export function useCopyFeedback() {
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null)
  const [copyError, setCopyError] = useState(false)

  const handleCopy = async (text: string, idx: number) => {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      // 権限拒否・非 HTTPS など。コピー済みの表示は出さず、手でコピーできることを伝える
      setCopyError(true)
      setTimeout(() => setCopyError(false), 4000)
      return
    }
    setCopyError(false)
    setCopiedIdx(idx)
    setTimeout(() => setCopiedIdx(null), 2000)
  }

  return { copiedIdx, copyError, handleCopy }
}
