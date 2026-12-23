import NextLink from 'next/link'
import { Box, Container, Divider, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { BackButton } from '@/components/common/BackButton'
import { loadTermsResource } from '@/lib/terms-server'

export const dynamic = 'force-dynamic'

export default async function TermsPage() {
  const document = await loadTermsResource('document')
  const published = typeof document?.terms_version === 'string' && document.terms_version
    && typeof document.body === 'string' && document.body

  return (
    <Container maxWidth="md" sx={{ py: { xs: 3, sm: 6 } }}>
      <BackButton />
      <Typography component="h1" variant="h4" fontWeight="bold" gutterBottom>利用規約</Typography>
      {published ? (
        <>
          <Typography variant="body2" color="text.secondary">
            施行日 <time dateTime={String(document.terms_version)}>{String(document.terms_version)}</time>
          </Typography>
          <Divider sx={{ my: 3 }} />
          <Box sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', lineHeight: 1.8 }}>{published}</Box>
        </>
      ) : document ? (
        <Typography>利用規約は公開準備中です。</Typography>
      ) : (
        <Alert severity="error">利用規約を読み込めませんでした。時間をおいてページを再読み込みしてください。</Alert>
      )}
      <Box sx={{ mt: 4 }}><NextLink href="/privacy" className="auth-link">プライバシーポリシー</NextLink></Box>
    </Container>
  )
}
