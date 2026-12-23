'use client'

import { useEffect, useState } from 'react'
import NextLink from 'next/link'
import { Box, Button, Checkbox, CircularProgress, FormControlLabel, Link, Stack } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import type { TermsVersions } from '@/lib/terms'

type State =
  | { kind: 'loading' }
  | { kind: 'error'; status?: number }
  | { kind: 'ready'; versions?: TermsVersions }

export function useTermsConsent(endpoint = '/api/terms/current') {
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [revision, setRevision] = useState(0)
  const [checked, setChecked] = useState(false)
  const reload = () => {
    setChecked(false)
    setState({ kind: 'loading' })
    setRevision((value) => value + 1)
  }

  useEffect(() => {
    const controller = new AbortController()
    fetch(endpoint, { cache: 'no-store', signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) {
          if (!controller.signal.aborted) setState({ kind: 'error', status: response.status })
          return
        }
        const data: unknown = await response.json()
        if (controller.signal.aborted) return
        if (typeof data !== 'object' || data === null) throw new Error()
        const required = 'required' in data ? data.required : 'registration_required' in data && data.registration_required
        if (typeof required !== 'boolean') throw new Error()
        if (!required) {
          setState({ kind: 'ready' })
        } else if ('terms_version' in data && typeof data.terms_version === 'string' && data.terms_version &&
                   'privacy_version' in data && typeof data.privacy_version === 'string' && data.privacy_version) {
          setState({ kind: 'ready', versions: { terms_version: data.terms_version, privacy_version: data.privacy_version } })
        } else {
          throw new Error()
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setState({ kind: 'error' })
      })
    return () => controller.abort()
  }, [endpoint, revision])

  return {
    state,
    checked,
    setChecked,
    reload,
    canSubmit: state.kind === 'ready' && (!state.versions || checked),
    versions: state.kind === 'ready' && checked ? state.versions : undefined,
  }
}

export function TermsConsentField({ consent, disabled = false }: {
  consent: ReturnType<typeof useTermsConsent>
  disabled?: boolean
}) {
  const { state, checked, setChecked, reload } = consent
  if (state.kind === 'loading') {
    return <Box sx={{ mb: 2 }}><CircularProgress size={20} aria-label="規約情報を読み込み中" /></Box>
  }
  if (state.kind === 'error') {
    return (
      <Alert severity="error" sx={{ mb: 2 }} action={<Button color="inherit" onClick={reload}>再試行</Button>}>
        規約情報を読み込めませんでした。
      </Alert>
    )
  }
  if (!state.versions) return null
  return (
    <Stack sx={{ mb: 2 }}>
      <Stack direction="row" flexWrap="wrap" columnGap={2}>
        <Link component={NextLink} href="/terms" target="_blank" rel="noreferrer">利用規約 ({state.versions.terms_version})</Link>
        <Link component={NextLink} href="/privacy" target="_blank" rel="noreferrer">プライバシーポリシー ({state.versions.privacy_version})</Link>
      </Stack>
      <FormControlLabel
        control={<Checkbox checked={checked} onChange={(_, value) => setChecked(value)} />}
        label="利用規約とプライバシーポリシーに同意します"
        disabled={disabled}
      />
    </Stack>
  )
}
