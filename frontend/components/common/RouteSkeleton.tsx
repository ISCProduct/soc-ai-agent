'use client'

import type { ReactNode } from 'react'
import { Box, Skeleton, Stack, Typography, type SxProps, type Theme } from '@mui/material'

/**
 * 一覧の画面の loading.tsx 用。画面と同じ外枠・見出しの位置に、画面の中と同じ形の Skeleton を出す（SOCAIAGENT-810）。
 *
 * 以前は RouteLoading（中央のスピナーと文）を出し、ページが描かれると画面の中の Skeleton に切り替わっていた。
 * 読み込みの表示の形が途中で大きく変わり、2回読み込んでいるように見えた（#2625 のレビュー）。
 *
 * 読み上げには、この枠が「〜を読み込み中」を1回だけ伝える（中の Skeleton には印を付けない）。
 * 戻るボタンは、押しても動かない間に押せるように見せないよう、同じ大きさの丸い Skeleton にする。
 */
export function RouteSkeleton({
  label,
  title,
  frameSx,
  titleVariant = 'h5',
  back = 'icon',
  headerSx,
  children,
}: {
  /** 読み上げで伝える文（例「選考管理を読み込み中...」） */
  label: string
  /** 画面の見出し。画面と同じ文を出す */
  title: string
  /** 画面のいちばん外の枠と同じ幅・余白 */
  frameSx: SxProps<Theme>
  titleVariant?: 'h4' | 'h5'
  /** 画面の戻るボタンの形。icon は見出しの左の丸いボタン、text は見出しの上の行の「戻る」ボタン */
  back?: 'icon' | 'text'
  /** 見出しの行の下の余白など */
  headerSx?: SxProps<Theme>
  /** 見出しより下の Skeleton（画面の中の読み込み中の表示と同じ形） */
  children: ReactNode
}) {
  return (
    <Box role="status" aria-label={label} sx={frameSx}>
      {back === 'text' && <Skeleton variant="rounded" width={88} height={36} sx={{ mb: 2 }} aria-hidden />}
      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 3, ...headerSx }}>
        {back === 'icon' && <Skeleton variant="circular" width={40} height={40} aria-hidden />}
        <Typography variant={titleVariant} component="h1" fontWeight="bold">
          {title}
        </Typography>
      </Stack>
      <Box aria-hidden>{children}</Box>
    </Box>
  )
}
