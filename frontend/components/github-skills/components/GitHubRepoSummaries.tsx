import {
  Box,
  Button,
  ButtonBase,
  Chip,
  CircularProgress,
  Divider,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { UI } from '@/lib/design/tokens'
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import GitHubIcon from '@mui/icons-material/GitHub'
import { DISABLED_TEXT_BUTTON_SX } from '../constants'
import type { GitHubRepo, RepoSummary } from '../types'

type GitHubRepoSummariesProps = {
  repos: GitHubRepo[]
  summaries: RepoSummary[]
  loading: boolean
  expandedRepo: string | false
  summarizingRepo: string | null
  onExpandRepo: (fullName: string | false) => void
  onSummarizeRepo: (fullName: string) => void
}

export function GitHubRepoSummaries({
  repos,
  summaries,
  loading,
  expandedRepo,
  summarizingRepo,
  onExpandRepo,
  onSummarizeRepo,
}: GitHubRepoSummariesProps) {
  if (repos.length === 0 && !loading) {
    return (
      <>
        <Divider sx={{ borderColor: UI.nightMuted, my: 3 }} />
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
          <AutoAwesomeIcon sx={{ color: UI.nightSoft, fontSize: 18 }} />
          <Typography variant="subtitle2" sx={{ color: UI.nightSoft }}>リポジトリAI要約</Typography>
        </Box>
        <Typography variant="body2" sx={{ color: UI.nightMuted }}>
          リポジトリが見つかりません。「同期」ボタンを押してGitHubデータを取得してください。
        </Typography>
      </>
    )
  }

  if (repos.length === 0) {
    return null
  }

  return (
    <>
      <Divider sx={{ borderColor: UI.nightMuted, my: 3 }} />
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
        <AutoAwesomeIcon sx={{ color: UI.nightSoft, fontSize: 18 }} />
        <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
          リポジトリAI要約
        </Typography>
        <Typography variant="caption" sx={{ color: UI.nightMuted, ml: 1 }}>
          {summaries.length}/{repos.length} 件生成済み
        </Typography>
      </Box>
      <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
        {repos.map(repo => {
          const summary = summaries.find(s => s.FullName === repo.FullName)
          const isExpanded = expandedRepo === repo.FullName
          const isSummarizing = summarizingRepo === repo.FullName
          const toggleSummary = summary ? {
            'aria-expanded': isExpanded,
            onClick: () => onExpandRepo(isExpanded ? false : repo.FullName),
          } : {}

          return (
            <Box
              key={repo.FullName}
              sx={{ bgcolor: UI.nightPanel, borderRadius: 1, border: 1, borderColor: UI.nightMuted }}
            >
              <Box
                sx={{
                  display: 'flex',
                  flexWrap: 'wrap',
                  alignItems: 'center',
                  px: { xs: 1, sm: 2 },
                  py: 1,
                  gap: 1,
                }}
              >
                <Box
                  component={summary ? ButtonBase : 'div'}
                  {...toggleSummary}
                  sx={{ display: 'flex', justifyContent: 'space-between', flex: '1 1 120px', minWidth: 0, gap: 1, textAlign: 'left' }}
                >
                  <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', minWidth: 0 }}>
                    <Typography component="span" variant="body2" sx={{ fontWeight: 600, color: UI.nightSoft, overflowWrap: 'anywhere' }}>
                      {repo.Name}
                    </Typography>
                    {repo.Language && (
                      <Chip
                        component="span"
                        label={repo.Language}
                        size="small"
                        sx={{ bgcolor: UI.nightStage, color: UI.nightMuted, border: 1, borderColor: UI.nightMuted, fontSize: '0.65rem', height: 18 }}
                      />
                    )}
                    {summary && (
                      <Chip
                        component="span"
                        label="要約済み"
                        size="small"
                        sx={{ bgcolor: UI.nightStage, color: UI.nightInk, border: 1, borderColor: UI.nightMuted, fontSize: '0.65rem', height: 18 }}
                      />
                    )}
                  </Box>
                  {summary && (
                    <ExpandMoreIcon
                      sx={{
                        color: UI.nightSoft,
                        fontSize: 18,
                        flexShrink: 0,
                        transform: isExpanded ? 'rotate(180deg)' : 'rotate(0deg)',
                        transition: 'transform 0.2s',
                      }}
                    />
                  )}
                </Box>
                <Button
                  size="small"
                  color="inherit"
                  startIcon={isSummarizing ? <CircularProgress size={12} color="inherit" /> : <AutoAwesomeIcon />}
                  onClick={() => onSummarizeRepo(repo.FullName)}
                  disabled={summarizingRepo !== null}
                  sx={{
                    color: UI.nightSoft,
                    fontSize: '0.7rem',
                    minWidth: 'unset',
                    px: 1,
                    ml: 'auto',
                    '&.Mui-disabled': DISABLED_TEXT_BUTTON_SX,
                  }}
                >
                  {isSummarizing ? '生成中...' : summary ? '再生成' : 'AI要約を生成'}
                </Button>
              </Box>

              {isExpanded && summary && (
                <Box sx={{ px: 2, pb: 2, borderTop: 1, borderColor: UI.nightMuted, overflowWrap: 'anywhere' }}>
                  <Typography variant="body2" sx={{ mt: 1.5, mb: 1.5 }}>
                    {summary.SummaryText}
                  </Typography>
                  {[
                    { label: '技術選定の理由', value: summary.TechReason },
                    { label: '解決した課題', value: summary.Challenge },
                    { label: '成果', value: summary.Achievement },
                  ].map(item => (
                    <Box key={item.label} sx={{ mb: 1 }}>
                      <Typography variant="caption" sx={{ color: UI.nightInk, fontWeight: 700 }}>
                        {item.label}
                      </Typography>
                      <Typography variant="body2" sx={{ color: UI.nightSoft }}>{item.value}</Typography>
                    </Box>
                  ))}
                </Box>
              )}
            </Box>
          )
        })}
      </Box>
    </>
  )
}

export type GitHubSkillsErrorAlertProps = {
  error: string
  needsReauth: boolean
  connecting: boolean
  onClearError: () => void
  onConnect: () => void
}

export function GitHubSkillsErrorAlert({
  error,
  needsReauth,
  connecting,
  onClearError,
  onConnect,
}: GitHubSkillsErrorAlertProps) {
  return (
    <Alert role="alert"
      severity={needsReauth ? 'warning' : 'error'}
      sx={{ mt: 2, mb: 1 }}
      onClose={onClearError}
      action={needsReauth ? (
        <Button
          color="inherit"
          size="small"
          startIcon={connecting ? <CircularProgress size={14} color="inherit" /> : <GitHubIcon />}
          onClick={onConnect}
          disabled={connecting}
        >
          再連携
        </Button>
      ) : undefined}
    >
      {error}
    </Alert>
  )
}
