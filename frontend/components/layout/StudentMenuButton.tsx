'use client'

import { Button } from '@mui/material'
import MenuIcon from '@mui/icons-material/Menu'
import { useTranslations } from '@/lib/i18n'

export function StudentMenuButton({ open, onClick }: { open: boolean; onClick: () => void }) {
  const t = useTranslations('nav')

  return (
    <Button
      variant="outlined"
      startIcon={<MenuIcon />}
      aria-label={t('menu.open')}
      aria-expanded={open}
      onClick={onClick}
      sx={{
        height: 44,
        px: 1.5,
        borderRadius: '12px',
        whiteSpace: 'nowrap',
        flexShrink: 0,
        '@media print': { display: 'none' },
      }}
    >
      {t('menu.button')}
    </Button>
  )
}
