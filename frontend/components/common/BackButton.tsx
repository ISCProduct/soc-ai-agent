'use client'

import { Button } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import Link from 'next/link'

export function BackButton({ marginBottom = 3 }: { marginBottom?: number }) {
  return (
    <Button component={Link} href="/" startIcon={<ArrowBackIcon />} sx={{ minHeight: 44, mb: marginBottom }}>
      ホームへ戻る
    </Button>
  )
}
