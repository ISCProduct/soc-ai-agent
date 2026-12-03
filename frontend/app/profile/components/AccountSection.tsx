'use client'

import { useRouter } from 'next/navigation'
import { Box, Button, Card, CardContent, Container, Divider, Typography } from '@mui/material'

type Props = {
  isGuest: boolean
  onDeleteClick: () => void
}

/** アカウント管理の欄（先生への相談・プライバシーポリシー・退会） */
export function AccountSection({ isGuest, onDeleteClick }: Props) {
  const router = useRouter()

  return (
    <Container maxWidth="lg" sx={{ pb: 6 }}>
      {/* 先生への相談（#2028） */}
      {!isGuest && (
        <Card sx={{ mb: 3, borderRadius: 2 }}>
          <CardContent sx={{ p: 3, display: 'flex', alignItems: { sm: 'center' }, justifyContent: 'space-between', gap: 2, flexDirection: { xs: 'column', sm: 'row' } }}>
            <Box>
              <Typography variant="subtitle1" component="h2" fontWeight="bold">先生への相談</Typography>
              <Typography variant="body2" color="text.secondary">進路や就職活動のことを、学校の先生に質問できます</Typography>
            </Box>
            <Button variant="outlined" onClick={() => router.push('/consultations')} sx={{ flexShrink: 0 }}>相談する</Button>
          </CardContent>
        </Card>
      )}
      <Divider sx={{ my: 4 }} />
      <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 2 }}>
        <Box>
          <Typography variant="body2" color="text.secondary">
            プライバシーポリシー・データ利用について
          </Typography>
          <Button size="small" onClick={() => router.push('/privacy')} sx={{ p: 0, minWidth: 0, textDecoration: 'underline' }}>
            プライバシーポリシーを確認
          </Button>
        </Box>
        <Button
          variant="outlined"
          color="error"
          size="small"
          onClick={onDeleteClick}
        >
          アカウントを退会する
        </Button>
      </Box>
    </Container>
  )
}
