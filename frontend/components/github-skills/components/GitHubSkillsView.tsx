import {
  Box,
  Button,
  Chip,
  CircularProgress,
  Paper,
  Typography,
} from '@mui/material'
import { alpha } from '@mui/material/styles'
import { Alert } from '@/components/common/Alert'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { UI } from '@/lib/design/tokens'
import { NIGHT_SURFACE_ATTR } from '@/lib/student-theme'
import GitHubIcon from '@mui/icons-material/GitHub'
import RefreshIcon from '@mui/icons-material/Refresh'
import { AXES_ORDER, CATEGORY_LABELS, DISABLED_TEXT_BUTTON_SX, RADAR_COLORS } from '../constants'
import { hasSkillScores } from '../utils'
import type { GitHubProfile, GitHubRepo, LanguageStat, RepoSummary, SkillScore } from '../types'
import { RADAR_CHART_WIDTH, RadarChart } from './RadarChart'
import { GitHubRepoSummaries, GitHubSkillsErrorAlert } from './GitHubRepoSummaries'

type GitHubSkillsViewProps = {
  scores: SkillScore[]
  profile: GitHubProfile | null
  langStats: LanguageStat[]
  repos: GitHubRepo[]
  summaries: RepoSummary[]
  loading: boolean
  syncing: boolean
  syncElapsedSeconds: number
  needsReauth: boolean
  error: string | null
  skillsError: boolean
  profileError: boolean
  summariesError: boolean
  connecting: boolean
  summarizingRepo: string | null
  expandedRepo: string | false
  setExpandedRepo: (fullName: string | false) => void
  handleSummarizeRepo: (fullName: string) => void
  handleConnect: () => void
  handleSync: () => void
  clearError: () => void
  refetch: () => void
}

/** セクション単位の取得失敗を示す、再試行ボタン付きの警告バー */
function SectionErrorAlert({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <Alert role="alert"
      severity="warning"
      sx={{ mb: 2 }}
      action={
        <Button color="inherit" size="small" onClick={onRetry}>
          再試行
        </Button>
      }
    >
      {message}
    </Alert>
  )
}

export function GitHubSkillsView({
  scores,
  profile,
  langStats,
  repos,
  summaries,
  loading,
  syncing,
  syncElapsedSeconds,
  needsReauth,
  error,
  skillsError,
  profileError,
  summariesError,
  connecting,
  summarizingRepo,
  expandedRepo,
  setExpandedRepo,
  handleSummarizeRepo,
  handleConnect,
  handleSync,
  clearError,
  refetch,
}: GitHubSkillsViewProps) {
  const showScores = hasSkillScores(scores)
  const { mode } = useStudentTheme()
  const radarColors = RADAR_COLORS[mode]

  return (
    <Paper {...NIGHT_SURFACE_ATTR} sx={{ p: { xs: 2, sm: 3 }, mt: 3, bgcolor: UI.nightStage, color: UI.nightInk, borderRadius: 2 }}>
      <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 1, mb: 2 }}>
        <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 1, minWidth: 0 }}>
          <GitHubIcon sx={{ color: UI.nightSoft }} />
          <Typography variant="h6" sx={{ fontWeight: 700 }}>
            GitHub スキル分析
          </Typography>
          {profile && (
            <Typography variant="body2" sx={{ color: UI.nightMuted, overflowWrap: 'anywhere' }}>
              @{profile.GitHubLogin}
            </Typography>
          )}
        </Box>
        <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
          {profile && (
            <Button
              size="small"
              startIcon={connecting ? <CircularProgress size={14} color="inherit" /> : <GitHubIcon />}
              onClick={handleConnect}
              disabled={connecting || syncing}
              color="inherit"
              sx={{ color: UI.nightSoft, fontSize: '0.75rem', '&.Mui-disabled': DISABLED_TEXT_BUTTON_SX }}
            >
              {connecting ? '連携中...' : '権限を更新'}
            </Button>
          )}
          <Button
            size="small"
            startIcon={syncing ? <CircularProgress size={14} color="inherit" /> : <RefreshIcon />}
            onClick={handleSync}
            disabled={syncing}
            color="inherit"
            sx={{ color: UI.nightSoft, fontSize: '0.75rem', '&.Mui-disabled': DISABLED_TEXT_BUTTON_SX }}
          >
            {syncing ? `同期中...(${syncElapsedSeconds}秒)` : '同期'}
          </Button>
        </Box>
      </Box>

      {syncing && syncElapsedSeconds >= 10 && (
        <Typography variant="caption" sx={{ color: UI.nightMuted, display: 'block', mb: 2 }}>
          リポジトリ数によっては1分ほどかかることがあります。しばらくお待ちください。
        </Typography>
      )}

      {profileError && (
        <SectionErrorAlert
          message="プロフィール情報の取得に失敗しました。通信状況をご確認のうえ、再試行してください。"
          onRetry={refetch}
        />
      )}

      {profile && (
        <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: { xs: 2, sm: 3 }, mb: 3 }}>
          {[
            { label: 'コントリビューション', value: profile.TotalContributions },
            { label: 'リポジトリ', value: profile.PublicRepos },
            { label: 'フォロワー', value: profile.Followers },
          ].map(item => (
            <Box key={item.label} sx={{ textAlign: 'center' }}>
              <Typography variant="h6" sx={{ color: UI.nightInk, fontWeight: 700 }}>
                {item.value}
              </Typography>
              <Typography variant="caption" sx={{ color: UI.nightMuted }}>
                {item.label}
              </Typography>
            </Box>
          ))}
        </Box>
      )}

      {skillsError && (
        <SectionErrorAlert
          message="スキルスコアの取得に失敗しました。通信状況をご確認のうえ、再試行してください。"
          onRetry={refetch}
        />
      )}

      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 3, alignItems: 'flex-start' }}>
        {showScores && (
          <Box sx={{ display: 'flex', flexDirection: 'column', alignItems: 'center', width: RADAR_CHART_WIDTH, maxWidth: '100%' }}>
            <RadarChart scores={scores} colors={radarColors} />
            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, mt: 1, justifyContent: 'center', maxWidth: '100%' }}>
              {AXES_ORDER.map(cat => {
                const s = scores.find(x => x.Category === cat)
                if (!s) return null
                const color = radarColors.categories[cat]
                return (
                  <Chip
                    key={cat}
                    label={`${CATEGORY_LABELS[cat]} ${s.Score.toFixed(1)}`}
                    size="small"
                    sx={{
                      bgcolor: alpha(color, 0.15),
                      color,
                      border: 1,
                      borderColor: color,
                      fontSize: '0.7rem',
                    }}
                  />
                )
              })}
            </Box>
          </Box>
        )}

        {langStats.length > 0 && (
          <Box sx={{ flex: 1, minWidth: 'min(180px, 100%)' }}>
            <Typography variant="subtitle2" sx={{ color: UI.nightSoft, mb: 1.5 }}>
              使用言語
            </Typography>
            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
              {langStats.map(stat => (
                <Chip
                  key={stat.Language}
                  label={`${stat.Language} ${stat.Percentage.toFixed(1)}%`}
                  size="small"
                  sx={{
                    bgcolor: UI.nightPanel,
                    color: UI.nightSoft,
                    border: 1,
                    borderColor: UI.nightMuted,
                    maxWidth: '100%',
                    fontSize: '0.75rem',
                  }}
                />
              ))}
            </Box>
          </Box>
        )}
      </Box>

      {error && (
        <GitHubSkillsErrorAlert
          error={error}
          needsReauth={needsReauth}
          connecting={connecting}
          onClearError={clearError}
          onConnect={handleConnect}
        />
      )}

      {!showScores && !loading && !skillsError && (
        <Typography variant="body2" sx={{ color: UI.nightMuted, textAlign: 'center', py: 2 }}>
          スキルデータがありません。「同期」ボタンでGitHubデータを取得してください。
        </Typography>
      )}

      {summariesError && (
        <Box sx={{ mt: 2 }}>
          <SectionErrorAlert
            message="リポジトリ要約の取得に失敗しました。通信状況をご確認のうえ、再試行してください。"
            onRetry={refetch}
          />
        </Box>
      )}

      {profile && (
        <GitHubRepoSummaries
          repos={repos}
          summaries={summaries}
          loading={loading}
          expandedRepo={expandedRepo}
          summarizingRepo={summarizingRepo}
          onExpandRepo={setExpandedRepo}
          onSummarizeRepo={handleSummarizeRepo}
        />
      )}
    </Paper>
  )
}
