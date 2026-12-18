'use client'

import { Box, ButtonBase } from '@mui/material'
import type { MouseEvent } from 'react'
import { focusRingSx, UI } from '@/lib/design/tokens'
import { overlayRect, type Finding } from '../utils'
import { NoBadge } from './ResumeFindingParts'

type ResumePdfOverlayProps = {
  /** このページの指摘 */
  findings: Finding[]
  selectedNo: number | null
  onSelect: (no: number) => void
}

const MIN_TARGET_SIZE = 44

/**
 * 書類のページに重ねる、番号つきの強調。位置はページに対する割合で決めるので、
 * ページを描く大きさ（画面幅）が変わっても同じ場所を指す。
 * 位置が分からない指摘（形式チェックなど）は重ねない。間違った場所を指さないため。
 */
export function ResumePdfOverlay({ findings, selectedNo, onSelect }: ResumePdfOverlayProps) {
  const overlays = findings.flatMap((finding) => {
    if (!finding.box) return []
    const rect = overlayRect(finding.box)
    return [{ finding, rect, area: rect.width * rect.height }]
  })
  // 小さい強調を前面に置き、Tab でたどる順番は指摘の一覧とそろえる。
  const layers = new Map(overlays.toSorted((a, b) => b.area - a.area).map(({ finding }, i) => [finding.no, i]))

  function selectAt(event: MouseEvent<HTMLDivElement>) {
    if (event.detail === 0) return
    const page = event.currentTarget.getBoundingClientRect()
    const x = event.clientX - page.left
    const y = event.clientY - page.top
    let nearest: { no: number; distance: number; area: number } | undefined

    for (const { finding, rect, area } of overlays) {
      const width = rect.width * page.width / 100
      const height = rect.height * page.height / 100
      const dx = Math.abs(x - (rect.left * page.width / 100 + width / 2))
      const dy = Math.abs(y - (rect.top * page.height / 100 + height / 2))
      if (dx > Math.max(width, MIN_TARGET_SIZE) / 2 || dy > Math.max(height, MIN_TARGET_SIZE) / 2) continue

      // 広げた領域が重なるときは原文に近い方を、同距離なら小さい方を選ぶ。
      const distance = Math.hypot(Math.max(0, dx - width / 2), Math.max(0, dy - height / 2))
      if (!nearest || distance < nearest.distance || (distance === nearest.distance && area < nearest.area)) {
        nearest = { no: finding.no, distance, area }
      }
    }
    if (nearest) onSelect(nearest.no)
  }

  return (
    <Box onClick={selectAt} sx={{ position: 'absolute', inset: 0, isolation: 'isolate', pointerEvents: 'none' }}>
      {overlays.map(({ finding: f, rect: r }) => {
        const selected = f.no === selectedNo
        return (
          <Box key={f.no} sx={{ position: 'absolute', left: `${r.left}%`, top: `${r.top}%`, width: `${r.width}%`, height: `${r.height}%`, zIndex: layers.get(f.no) }}>
            <ButtonBase
              onClick={(event) => {
                // キーボードや支援技術からの操作は、フォーカス中の指摘を選ぶ。
                if (event.detail === 0) onSelect(f.no)
              }}
              aria-pressed={selected}
              aria-label={`指摘${f.no}を選ぶ: ${f.quote || f.message}`}
              sx={{
                position: 'absolute',
                inset: 0,
                pointerEvents: 'auto',
                borderRadius: '4px',
                // 文字が読めるよう、塗りは薄くする
                bgcolor: selected ? `color-mix(in srgb, ${UI.mark} 14%, transparent)` : `color-mix(in srgb, ${UI.flag} 10%, transparent)`,
                boxShadow: selected ? `inset 0 0 0 3px ${UI.mark}` : `inset 0 0 0 1.5px ${UI.flag}`,
                '&.Mui-focusVisible': focusRingSx(),
                '&::after': {
                  content: '""',
                  position: 'absolute',
                  left: '50%',
                  top: '50%',
                  transform: 'translate(-50%, -50%)',
                  width: `max(100%, ${MIN_TARGET_SIZE}px)`,
                  height: `max(100%, ${MIN_TARGET_SIZE}px)`,
                },
              }}
            />
            <Box sx={{ position: 'absolute', left: 0, top: '50%', transform: 'translate(-115%, -50%)', pointerEvents: 'none' }}>
              <NoBadge no={f.no} selected={selected} size={22} onFlag />
            </Box>
          </Box>
        )
      })}
    </Box>
  )
}
