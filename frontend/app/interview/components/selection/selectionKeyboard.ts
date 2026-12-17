import type { KeyboardEvent } from 'react'

export function activateOnEnterOrSpace(event: KeyboardEvent, action: () => void) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    action()
  }
}

/**
 * 矢印キー・Home・End で移る先の位置（#2215）。端から先は反対の端へ回る。移るキーでなければ null。
 * 職種（radiogroup）と検索結果（listbox）で使う（WAI-ARIA の Radio Group / Listbox の操作に合わせる）。
 */
export function arrowKeyTarget(key: string, index: number, count: number): number | null {
  if (count <= 0) return null
  switch (key) {
    case 'ArrowDown':
    case 'ArrowRight':
      return (index + 1) % count
    case 'ArrowUp':
    case 'ArrowLeft':
      return (index - 1 + count) % count
    case 'Home':
      return 0
    case 'End':
      return count - 1
    default:
      return null
  }
}

/** 同じ親の中で、同じ role の index 番目の要素へフォーカスを移す。 */
export function focusSiblingByRole(event: KeyboardEvent<HTMLElement>, role: string, index: number) {
  const items = event.currentTarget.parentElement?.querySelectorAll<HTMLElement>(`[role="${role}"]`)
  items?.[index]?.focus()
}
