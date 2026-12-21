import Link from 'next/link'
import { Box, Button, Link as MuiLink } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import { UI } from '@/lib/design/tokens'
import { MIN_TAP_SIZE } from './lobbyStyles'

/** 上の細い帯。左に「戻る」、右にサービス名。 */
export default function LobbyHeader({ onBack }: { onBack: () => void }) {
  return (
    <Box
      component="header"
      sx={{
        px: { xs: 1, md: 3 },
        display: 'flex',
        justifyContent: 'space-between',
        alignItems: 'center',
        bgcolor: UI.field,
        borderBottom: `1px solid ${UI.ruleSoft}`,
      }}
    >
      <Button
        onClick={onBack}
        startIcon={<ArrowBackIcon />}
        sx={{ minHeight: MIN_TAP_SIZE, color: UI.mark, fontWeight: 600 }}
      >
        企業・職種の選択へ戻る
      </Button>
      <MuiLink component={Link} href="/" underline="hover"
        sx={{ display: 'inline-flex', alignItems: 'center', minHeight: MIN_TAP_SIZE, fontSize: 14, fontWeight: 600, color: UI.inkSoft, pr: 1 }}>
        AI面接練習
      </MuiLink>
    </Box>
  )
}
