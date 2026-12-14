'use client'

import Link from 'next/link'
import { ButtonBase, Typography } from '@mui/material'
import { useTranslations } from '@/lib/i18n'

export function StudentHomeLink({ onClick }: { onClick?: () => void }) {
  const t = useTranslations('nav')

  return (
    <ButtonBase
      component={Link}
      href="/"
      onClick={onClick}
      aria-label={t('home.brandLink')}
      sx={{ minHeight: 44, minWidth: 0, borderRadius: 1, color: 'text.primary', justifyContent: 'flex-start' }}
    >
      <Typography component="span" variant="subtitle1" noWrap fontWeight={700}>
        {t('home.brand')}
      </Typography>
    </ButtonBase>
  )
}
