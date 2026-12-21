'use client'

import { useState, type FormEvent } from 'react'
import NextLink from 'next/link'
import { Box, Button, Card, CardContent, Container, Stack, Typography } from '@mui/material'
import { TermsConsentField, useTermsConsent } from '@/components/auth/TermsConsentField'
import { Alert } from '@/components/common/Alert'
import { authService } from '@/lib/auth'
import { companyAuthService } from '@/lib/company/auth'
import { DeleteAccountDialog } from '@/components/profile/DeleteAccountDialog'
import { TrainingConsentCard } from '@/components/profile/TrainingConsentCard'
import { useDeleteAccount } from '@/app/profile/useDeleteAccount'
import type { TermsPortal } from '@/lib/terms'

export function TermsConsentPageContent({ portal, returnPath }: { portal: TermsPortal; returnPath: string }) {
  const consent = useTermsConsent(`/api/terms/status?portal=${portal}`)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const deleteAccount = useDeleteAccount()
  const login = portal === 'company' ? '/company-portal/sign-in' : '/login'

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!consent.versions || busy) return
    setBusy(true)
    setError('')
    try {
      const response = await fetch(`/api/terms/consent?portal=${portal}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(consent.versions),
      })
      if (response.ok) {
        window.location.replace(returnPath)
        return
      }
      if (response.status === 409) {
        consent.reload()
        setError('規約が更新されました。最新版を確認して、あらためて同意してください。')
      } else if (response.status === 401) {
        consent.reload()
      } else {
        setError('同意を保存できませんでした。もう一度お試しください。')
      }
    } catch {
      setError('同意を保存できませんでした。接続を確認して、もう一度お試しください。')
    }
    setBusy(false)
  }

  async function logout() {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (portal === 'company') await companyAuthService.logout(true)
      else await authService.logout(true)
      window.location.replace(login)
    } catch {
      setError('ログアウトできませんでした。もう一度お試しください。')
      setBusy(false)
    }
  }

  const needsConsent = consent.state.kind === 'ready' && !!consent.state.versions
  const needsLogin = consent.state.kind === 'error' && consent.state.status === 401

  return (
    <Container maxWidth="sm" sx={{ py: { xs: 3, sm: 8 } }}>
      <Card>
        <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
          <Typography component="h1" variant="h5" fontWeight="bold" gutterBottom>利用規約とプライバシーポリシー</Typography>
          {error && <Alert severity="error" sx={{ mb: 2 }}>{error}</Alert>}
          {needsLogin ? (
            <Button component={NextLink} href={login} variant="contained">ログインする</Button>
          ) : (
            <Box component="form" onSubmit={submit}>
              {needsConsent && <Typography sx={{ mb: 2 }}>サービスを利用するには、最新版を確認して同意してください。</Typography>}
              <TermsConsentField consent={consent} disabled={busy} />
              <Stack spacing={1} direction={{ xs: 'column', sm: 'row' }}>
                {needsConsent && <Button variant="contained" type="submit" disabled={!consent.canSubmit || busy}>同意して続ける</Button>}
                {consent.state.kind === 'ready' && !needsConsent && (
                  <Button href={returnPath} variant="contained">サービスに戻る</Button>
                )}
                <Button onClick={logout} disabled={busy}>ログアウト</Button>
                <Button component={NextLink} href="/contact">お問い合わせ</Button>
              </Stack>
              {portal === 'student' && consent.state.kind !== 'loading' && (
                <Box sx={{ mt: 2, pt: 2, borderTop: '1px solid', borderColor: 'divider' }}>
                  <Typography variant="body2" color="text.secondary">規約に同意しなくても、退会や学習利用への同意の取り消しができます。</Typography>
                  <Button color="error" sx={{ mt: 1 }} onClick={deleteAccount.openDialog} disabled={busy}>退会する</Button>
                </Box>
              )}
            </Box>
          )}
        </CardContent>
      </Card>
      {portal === 'student' && !needsLogin && consent.state.kind !== 'loading' && (
        <Box sx={{ mt: 2 }}>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>学習利用への同意を取り消すには、スイッチをオフにしてください。</Typography>
          <TrainingConsentCard revokeOnly disabled={busy || deleteAccount.deleting} />
          <DeleteAccountDialog
            open={deleteAccount.open}
            deleting={deleteAccount.deleting}
            error={deleteAccount.error}
            onDismissError={deleteAccount.dismissError}
            onClose={deleteAccount.close}
            onConfirm={deleteAccount.confirm}
          />
        </Box>
      )}
    </Container>
  )
}
