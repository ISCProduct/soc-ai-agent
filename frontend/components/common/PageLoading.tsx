'use client'

import { Box, CircularProgress, Typography, type SxProps, type Theme } from '@mui/material'

type PageLoadingProps = {
  message?: string
  showBrand?: boolean
  fullScreen?: boolean
  spinnerSize?: number
  sx?: SxProps<Theme>
}

export function PageLoading({
  message = '読み込み中...',
  showBrand = true,
  fullScreen = true,
  spinnerSize,
  sx = [],
}: PageLoadingProps) {
  return (
    // 読み込み中であることを読み上げに伝える（#2217）。RouteLoading もこれを使う。
    // aria-busy は付けない（busy の間は読み上げが抑えられ、この部品は busy を戻さずに外れるため。#2217 のレビュー）
    <Box
      role="status"
      aria-label={message}
      sx={[{
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        gap: 2,
        ...(fullScreen
          ? { minHeight: '100vh', bgcolor: '#f5f5f5' }
          : { flex: 1, minHeight: 240, width: '100%' }),
      }, ...(Array.isArray(sx) ? sx : [sx])]}
    >
      {showBrand && (
        <Typography variant="h6" sx={{ fontWeight: 700, color: 'primary.main' }}>
          IT業界キャリアエージェント
        </Typography>
      )}
      <CircularProgress color="primary" size={spinnerSize} aria-hidden />
      <Typography variant="body2" color="text.secondary">
        {message}
      </Typography>
    </Box>
  )
}
