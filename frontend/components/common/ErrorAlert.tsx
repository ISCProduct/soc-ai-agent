import type { ReactNode } from 'react'
import { type AlertProps } from '@mui/material'
import { Alert } from '@/components/common/Alert'

type ErrorAlertProps = Omit<AlertProps, 'severity' | 'children'> & {
  error?: string | null
  children?: ReactNode
}

export function ErrorAlert({ error, sx, children, ...rest }: ErrorAlertProps) {
  if (!error) return null
  const sxList = Array.isArray(sx) ? sx : [sx]
  return (
    <Alert severity="error" closeText="閉じる" {...rest} sx={[{ mb: 2 }, ...sxList]}>
      {error}
      {children}
    </Alert>
  )
}

