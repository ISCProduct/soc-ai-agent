'use client'

import { Box, CircularProgress, Typography } from '@mui/material'

type PageLoadingProps = {
  message?: string
  fullScreen?: boolean
}

export function PageLoading({
  message = '読み込み中...',
  fullScreen = true,
}: PageLoadingProps) {
  return (
    // 読み込み中であることを読み上げに伝える（#2217）。RouteLoading もこれを使う。
    // aria-busy は付けない（busy の間は読み上げが抑えられ、この部品は busy を戻さずに外れるため。#2217 のレビュー）
    <Box
      role="status"
      sx={{
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        gap: 2,
        ...(fullScreen
          ? { minHeight: 'var(--student-content-height, 100dvh)', bgcolor: '#f5f5f5' }
          : { flex: 1, minHeight: 240, width: '100%' }),
      }}
    >
      <CircularProgress color="primary" />
      <Typography variant="body2" color="text.secondary">
        {message}
      </Typography>
    </Box>
  )
}
