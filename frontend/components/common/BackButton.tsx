'use client'

import { Button, IconButton, Tooltip } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import Link from 'next/link'

export function BackButton({ iconOnly = false }: { iconOnly?: boolean } = {}) {
  const label = 'ホームへ戻る'

  if (iconOnly) {
    return (
      <Tooltip title={label}>
        <IconButton component={Link} href="/" aria-label={label} sx={{ width: 44, height: 44 }}>
          <ArrowBackIcon />
        </IconButton>
      </Tooltip>
    )
  }

  return (
    <Button component={Link} href="/" startIcon={<ArrowBackIcon />} sx={{ minHeight: 44, mb: 3 }}>
      {label}
    </Button>
  )
}
