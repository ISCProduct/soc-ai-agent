import { Box, Button, CircularProgress, Paper, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { UI } from '@/lib/design/tokens'
import { NIGHT_SURFACE_ATTR } from '@/lib/student-theme'
import GitHubIcon from '@mui/icons-material/GitHub'

type GitHubSkillsNotLinkedProps = {
  connecting: boolean
  onConnect: () => void
}

export function GitHubSkillsNotLinked({ connecting, onConnect }: GitHubSkillsNotLinkedProps) {
  return (
    <Paper {...NIGHT_SURFACE_ATTR} sx={{ p: { xs: 2, sm: 3 }, mt: 3, bgcolor: UI.nightStage, color: UI.nightInk, borderRadius: 2 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
        <GitHubIcon sx={{ color: UI.nightSoft }} />
        <Typography variant="h6" sx={{ fontWeight: 700 }}>
          GitHub スキル分析
        </Typography>
      </Box>
      <Alert
        severity="info"
        sx={{ mb: 2, bgcolor: UI.nightPanel, color: UI.nightInk, '& .MuiAlert-icon': { color: UI.nightSoft } }}
      >
        GitHubアカウントが連携されていません。GitHubでログインするとスキル分析が自動的に生成されます。
      </Alert>
      <Button
        variant="outlined"
        color="inherit"
        startIcon={connecting ? <CircularProgress size={16} color="inherit" /> : <GitHubIcon />}
        onClick={onConnect}
        disabled={connecting}
        sx={{
          bgcolor: UI.nightPanel,
          borderColor: UI.nightMuted,
          '&:hover': { borderColor: UI.nightInk },
          '&.Mui-disabled': { color: UI.nightMuted, borderColor: UI.nightMuted, borderStyle: 'dashed' },
        }}
      >
        {connecting ? '連携中...' : 'GitHubと連携する'}
      </Button>
    </Paper>
  )
}
