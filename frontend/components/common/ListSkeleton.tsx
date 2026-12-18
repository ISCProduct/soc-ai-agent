import { Box, Skeleton, Stack, TableCell, TableRow } from '@mui/material'
import { visuallyHidden } from '@mui/utils'

/**
 * 一覧・カード群の読み込み中表示（§23）。
 *
 * 中央にスピナーを1つ置くと、読み込み後にレイアウトが跳ねる。
 * 確定後と同じ形の枠を先に出す。読み上げ環境には「読み込み中」を1回だけ伝える。
 */
export function ListSkeleton({
  rows = 3,
  rowHeight,
  label = '読み込み中',
  announce = true,
}: {
  rows?: number
  /** 一覧の実データ1件分に合わせる高さ（px）。 */
  rowHeight?: number
  label?: string
  /** false なら読み上げの印（role="status"）を付けない。外側の枠がまとめて伝えるとき（RouteSkeleton）に使う */
  announce?: boolean
}) {
  return (
    <Box {...(announce ? { role: 'status', 'aria-label': label } : { 'aria-hidden': true })}>
      {announce && <Box component="span" sx={visuallyHidden}>{label}</Box>}
      <Stack spacing={1.5} aria-hidden>
        {Array.from({ length: rows }, (_, i) => (
          <Box key={i} sx={{
            p: rowHeight === undefined ? 2 : 1,
            minHeight: rowHeight,
            border: 1,
            borderColor: 'divider',
            borderRadius: 2,
          }}>
            <Skeleton variant="text" width="40%" height={rowHeight === undefined ? 28 : 18} />
            <Skeleton variant="text" width="70%" height={rowHeight === undefined ? undefined : 12} />
            {rowHeight === undefined && <Skeleton variant="text" width="55%" />}
          </Box>
        ))}
      </Stack>
    </Box>
  )
}

/** 表の読み込み中表示。<TableBody> の中に置く。 */
export function TableSkeletonRows({ rows = 5, columns, rowHeight, label = '読み込み中' }: {
  rows?: number
  columns: number
  rowHeight?: number
  label?: string
}) {
  return (
    <>
      {Array.from({ length: rows }, (_, r) => (
        <TableRow key={r} sx={{ height: rowHeight }}>
          {Array.from({ length: columns }, (_, c) => (
            <TableCell key={c}>
              {r === 0 && c === 0 ? <Box component="span" role="status" aria-label={label} sx={visuallyHidden}>{label}</Box> : null}
              <Skeleton variant="text" aria-hidden />
            </TableCell>
          ))}
        </TableRow>
      ))}
    </>
  )
}
