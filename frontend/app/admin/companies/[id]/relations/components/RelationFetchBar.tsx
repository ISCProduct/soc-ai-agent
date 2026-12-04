'use client'

import { Box, Button, CircularProgress, Stack, Typography } from '@mui/material'
import { formatFetchedAt } from '../types'

/** 「情報の取得・保存」の帯。下書きの取得・確定して保存・最新の情報に更新の3つの操作 */
export function RelationFetchBar({
  relationsFetchedAt,
  previewPending,
  canFetch,
  busy,
  aiLoading,
  confirmLoading,
  forceLoading,
  onAiFetch,
  onConfirmSave,
  onForceFetchAndSave,
}: {
  relationsFetchedAt: string | null
  previewPending: boolean
  /** 企業名が入っていれば取得できる */
  canFetch: boolean
  busy: boolean
  aiLoading: boolean
  confirmLoading: boolean
  forceLoading: boolean
  onAiFetch: () => void
  onConfirmSave: () => void
  onForceFetchAndSave: () => void
}) {
  return (
    <Box
      sx={{
        mb: 2,
        p: 2,
        border: '1px solid',
        borderColor: 'divider',
        borderRadius: 1,
        bgcolor: 'background.paper',
      }}
    >
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        spacing={2}
        alignItems={{ md: 'center' }}
        justifyContent="space-between"
      >
        <Box sx={{ minWidth: 0 }}>
          <Typography fontWeight={700} sx={{ mb: 0.25 }}>
            情報の取得・保存
          </Typography>
          <Typography variant="body2" color="text.secondary">
            最終取得: {formatFetchedAt(relationsFetchedAt)}
            {previewPending ? ' ／ いまは下書きを編集中です' : ''}
          </Typography>
        </Box>
        <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
          <Button
            variant="outlined"
            color="secondary"
            onClick={onAiFetch}
            disabled={!canFetch || busy}
            startIcon={aiLoading ? <CircularProgress size={16} color="inherit" /> : null}
          >
            {aiLoading ? '取得中…' : '情報を取得して確認'}
          </Button>
          <Button
            variant="contained"
            color="primary"
            onClick={onConfirmSave}
            disabled={!previewPending || busy}
            startIcon={confirmLoading ? <CircularProgress size={16} color="inherit" /> : null}
            disableElevation
          >
            {confirmLoading ? '保存中…' : '確定して保存'}
          </Button>
          <Button
            variant="outlined"
            onClick={onForceFetchAndSave}
            disabled={busy}
            startIcon={forceLoading ? <CircularProgress size={16} color="inherit" /> : null}
          >
            {forceLoading ? '更新中…' : '最新の情報に更新'}
          </Button>
        </Stack>
      </Stack>
    </Box>
  )
}
