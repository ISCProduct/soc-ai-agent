'use client'

import { useEffect } from 'react'
import { useRouter } from 'next/navigation'
import { Box, Typography } from '@mui/material'
import { getResultsPathOrChat } from '@/lib/results-navigation'

export default function PageContent() {
  const router = useRouter()

  useEffect(() => {
    router.replace(getResultsPathOrChat())
  }, [router])

  return (
    <Box sx={{ p: 4 }}>
      {/* 移動するまでの短い画面だが、見出しで移動する人に何の画面かを伝える（SOCAIAGENT-1021） */}
      <Typography variant="body2" component="h1" color="text.secondary">
        結果ページへ移動中です...
      </Typography>
    </Box>
  )
}
