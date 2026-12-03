'use client'

import type { MouseEvent } from 'react'
import { Box } from '@mui/material'
import { usePathname } from 'next/navigation'
import { shouldShowStudentBottomNav } from '@/lib/sidebar-nav'
import { UI } from '@/lib/design/tokens'

/** 本文の印。画面が本文の入口をはっきり決めたいときは、この id を付ける。 */
export const MAIN_CONTENT_ID = 'main-content'

/**
 * 本文の入口を探す。学生画面には共通の <main> が無く、見出しの置き場所も画面ごとに違うため、
 * 「#main-content → <main> → 最初の h1 → 最初の h2」の順に探す（#2215）。
 */
export function findMainContent(doc: Document = document): HTMLElement | null {
  return (
    doc.getElementById(MAIN_CONTENT_ID) ??
    doc.querySelector<HTMLElement>('main, [role="main"]') ??
    doc.querySelector<HTMLElement>('h1') ??
    doc.querySelector<HTMLElement>('h2')
  )
}

/**
 * 学生画面の「本文へスキップ」（#2215）。最初の Tab で出て、Enter で本文の入口へフォーカスを移す。
 * 管理画面・企業ポータルは自分のシェルにスキップリンクを持つので、学生画面（下部ナビを出す画面）だけに出す。
 */
export function SkipToContentLink() {
  const pathname = usePathname() || ''
  if (!shouldShowStudentBottomNav(pathname)) return null

  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    const target = findMainContent()
    if (!target) return
    event.preventDefault()
    // 見出しなど、もとはフォーカスできない要素にも移れるようにする（Tab の順には入れない）
    if (!target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1')
    target.focus()
    target.scrollIntoView?.({ block: 'start' })
  }

  return (
    <Box
      component="a"
      href={`#${MAIN_CONTENT_ID}`}
      onClick={handleClick}
      sx={{
        position: 'absolute',
        left: -9999,
        top: 0,
        zIndex: (t) => t.zIndex.tooltip + 1,
        px: 2,
        py: 1.5,
        borderRadius: 1,
        bgcolor: UI.field,
        color: UI.ink,
        fontWeight: 700,
        textDecoration: 'underline',
        '&:focus': { left: 8, top: 8 },
        // 表示設定に追従する focusRingSx() は #2626（#2219）で入る。それまでは他の部品と同じ固定の枠
        '&:focus-visible': { outline: `2px solid ${UI.mark}`, outlineOffset: 2 },
        '@media print': { display: 'none' },
      }}
    >
      本文へスキップ
    </Box>
  )
}
