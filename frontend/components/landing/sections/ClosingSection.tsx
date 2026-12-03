import { Box, Button, Container, Typography } from '@mui/material'
import { LP, GENKO_GRID } from '../tokens'
import { ctaSx } from './LandingSection'

/** クロージング。 */
export function ClosingSection() {
  return (
    <Box
      sx={{
        borderTop: `2px solid ${LP.ink}`,
        bgcolor: LP.ink,
        color: LP.paper,
        ...GENKO_GRID(28, 'rgba(255,255,255,.06)'),
      }}
    >
      <Container
        maxWidth="md"
        sx={{ px: { xs: 2.5, md: 5 }, py: { xs: 8, md: 12 }, textAlign: 'center' }}
      >
        <Typography
          component="p"
          sx={{
            fontSize: { xs: 23, md: 34 },
            fontWeight: 700,
            lineHeight: 1.6,
            letterSpacing: '.01em',
          }}
        >
          登録して、最初の質問に
          <Box component="br" sx={{ display: { md: 'none' } }} />
          答えるところから。
        </Typography>
        <Typography
          sx={{ mt: 3, fontSize: 13.5, color: 'rgba(250,248,244,.68)', lineHeight: 2.1 }}
        >
          在校生の利用は学校の導入に含まれます。学生個人への課金はありません。
        </Typography>
        <Button
          href="/login"
          disableElevation
          variant="contained"
          sx={{
            ...ctaSx,
            mt: 5,
            bgcolor: LP.paper,
            color: LP.ink,
            boxShadow: `4px 4px 0 ${LP.seal}`,
            '&:hover': {
              bgcolor: LP.card,
              transform: 'translate(2px, 2px)',
              boxShadow: `2px 2px 0 ${LP.seal}`,
            },
          }}
        >
          無料で診断を始める
        </Button>
      </Container>
    </Box>
  )
}
