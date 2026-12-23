'use client'

import { ResumeShareManagement } from '@/components/resume-sharing/ResumeShareManagement'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ErrorState } from '@/components/common/ErrorState'
import { useState, useEffect, Suspense, useCallback } from 'react'
import { formatDate } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import {
  Box,
  Paper,
  Typography,
  Button,
  Card,
  CardContent,
  Stack,
  Chip,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogContentText,
  DialogActions,
  Snackbar,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { VideoCall } from '@mui/icons-material'
import { BackButton } from '@/components/common/BackButton'
import { authService } from '@/lib/auth'
import { getResultsPathOrChat } from '@/lib/results-navigation'
import { fetchWithTimeout } from '@/lib/fetch-timeout'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { ABOVE_BOTTOM_NAV_SX, SNACKBAR_AUTO_HIDE_MS } from '@/lib/sidebar-nav'
import {
  STATUS_COLORS,
  STATUS_ICONS,
  STATUS_LABELS,
  UNKNOWN_STATUS_ICON,
  isTerminalStatus,
  userNextStatuses,
} from '@/lib/application-status'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import {
  MEETING_PROVIDER_LABELS,
  SELECTION_STAGE_LABELS,
  formatInterviewAt,
  isAllowedMeetingUrl,
  type SelectionInterview,
} from '@/lib/selection-interview'
import ApplicationsLoading from './loading'

interface Application {
  id: number
  company_id: number
  company_name: string
  company_industry: string
  match_id: number
  status: string
  notes: string
  applied_at: string | null
  status_updated_at: string | null
  // 本選考の面接の予定（SOCAIAGENT-911）。選考が終わった応募の分はサーバーが返さない。
  interviews?: SelectionInterview[]
}

// 面接の開始からこの時間を過ぎたら「終了」とみなし、参加ボタンを出さない。
const INTERVIEW_JOINABLE_MS = 3 * 60 * 60 * 1000

/** 面接の予定と参加ボタン。リンクは選んだツールの https の URL のときだけ開ける。 */
function InterviewSchedule({ companyName, interviews }: { companyName: string; interviews: SelectionInterview[] }) {
  const now = Date.now()
  return (
    <Box component="section" aria-label={`${companyName}の面接の予定`} sx={{ mt: 1.5 }}>
      <Typography variant="subtitle2" component="h3" fontWeight="bold">
        面接の予定
      </Typography>
      <Stack component="ul" spacing={1} sx={{ listStyle: 'none', m: 0, mt: 0.5, p: 0 }}>
        {interviews.map(iv => {
          const stageLabel = SELECTION_STAGE_LABELS[iv.stage]
          const ended = new Date(iv.scheduled_at).getTime() + INTERVIEW_JOINABLE_MS < now
          const linkOk = isAllowedMeetingUrl(iv.meeting_provider, iv.meeting_url)
          return (
            <Stack
              component="li"
              key={iv.id}
              direction={{ xs: 'column', sm: 'row' }}
              alignItems={{ xs: 'flex-start', sm: 'center' }}
              justifyContent="space-between"
              gap={1}
            >
              <Typography variant="body2">
                {stageLabel}：{formatInterviewAt(iv.scheduled_at)}（{MEETING_PROVIDER_LABELS[iv.meeting_provider]}）
              </Typography>
              {ended ? (
                <Typography variant="caption" color="text.secondary">
                  終了しました
                </Typography>
              ) : linkOk ? (
                <Button
                  variant="contained"
                  startIcon={<VideoCall aria-hidden />}
                  href={iv.meeting_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  aria-label={`${companyName}の${stageLabel}に参加する（${MEETING_PROVIDER_LABELS[iv.meeting_provider]}が新しいタブで開きます）`}
                  sx={{ minHeight: 44 }}
                >
                  面接に参加
                </Button>
              ) : (
                <Typography variant="caption" color="text.secondary">
                  面接リンクを確認できません。企業からの案内を確認してください
                </Typography>
              )}
            </Stack>
          )
        })}
      </Stack>
    </Box>
  )
}

/** ステータスの字形（文字のラベルと並べるので、読み上げには出さない） */
function StatusIcon({ status }: { status: string }) {
  const Icon = STATUS_ICONS[status] ?? UNKNOWN_STATUS_ICON
  return <Icon aria-hidden data-testid={`status-icon-${status}`} />
}

type FinalStatus = 'accepted' | 'withdrawn'

const isFinalStatus = (s: string): s is FinalStatus => s === 'accepted' || s === 'withdrawn'

// 学生側から戻せない結果の確定。ボタン・確認・通知の文言を具体的にする（SOCAIAGENT-1009）。
const FINAL_ACTIONS: Record<
  FinalStatus,
  { button: string; confirm: string; title: (c: string) => string; body: string; success: (c: string) => string; failure: string }
> = {
  accepted: {
    button: '内定を承諾する',
    confirm: '内定承諾を確定する',
    title: c => `${c}の内定を承諾しますか`,
    body: '承諾すると、この結果は自分では元に戻せません。内容を確認のうえ、確定してください。',
    success: c => `${c}の内定承諾を記録しました`,
    failure: '内定承諾を記録できませんでした。もう一度お試しください',
  },
  withdrawn: {
    button: '辞退する',
    confirm: '辞退を確定する',
    title: c => `${c}への応募を辞退しますか`,
    body: '辞退すると、この選考には戻れず、自分では元に戻せません。内容を確認のうえ、確定してください。',
    success: c => `${c}への辞退を記録しました`,
    failure: '辞退を記録できませんでした。もう一度お試しください',
  },
}

function ApplicationsContent() {
  const router = useRouter()

  const [applications, setApplications] = useState<Application[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [confirming, setConfirming] = useState<{ app: Application; status: FinalStatus } | null>(null)
  const [saving, setSaving] = useState(false)
  const [snackbar, setSnackbar] = useState<{ open: boolean; message: string; severity: 'success' | 'error' }>({
    open: false,
    message: '',
    severity: 'success',
  })

  const loadApplications = useCallback(async () => {
    setLoading(true)
    setLoadError(null)
    try {
      const res = await fetchWithTimeout('/api/applications', {
        headers: authService.getUserFetchHeaders(),
        cache: 'no-store',
      })
      if (!res.ok) throw new Error('取得失敗')
      const data = await res.json()
      setApplications(data.applications || [])
    } catch {
      setLoadError('応募データの取得に失敗しました')
      setApplications([])
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user || user.is_guest) {
      router.replace('/login')
      return
    }
    void loadApplications()
  }, [router, loadApplications])

  const saveFinal = async (target: { app: Application; status: FinalStatus }) => {
    const { app, status } = target
    setSaving(true)
    try {
      const res = await fetch(`/api/applications/${app.id}`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getUserFetchHeaders(),
        },
        body: JSON.stringify({ status }),
      })
      if (!res.ok) {
        let message = FINAL_ACTIONS[status].failure
        try {
          const body = await res.json()
          if (body?.error) message = body.error
        } catch { /* ignore parse error */ }
        throw new Error(message)
      }
      setApplications(prev => prev.map(a => (a.id === app.id ? { ...a, status } : a)))
      setSnackbar({ open: true, message: FINAL_ACTIONS[status].success(app.company_name), severity: 'success' })
      setConfirming(null)
    } catch (e) {
      setSnackbar({ open: true, message: e instanceof Error ? e.message : FINAL_ACTIONS[status].failure, severity: 'error' })
      setConfirming(null)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Box sx={{ maxWidth: 800, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <BackButton marginBottom={1} />
      <Typography variant="h5" component="h1" fontWeight="bold" mb={3}>
        選考管理
      </Typography>

      {loading ? (
        <ListSkeleton rows={3} label="応募を読み込み中" />
      ) : loadError ? (
        <ErrorState title={loadError} onRetry={() => void loadApplications()} retryLabel="再試行" />
      ) : applications.length === 0 ? (
        <Paper>
          <EmptyState
            title="まだ応募した企業はありません"
            description="応募した企業の選考の進み具合を、ここで管理できます。"
            action={
              <Button variant="contained" onClick={() => router.push(getResultsPathOrChat())}>
                おすすめ企業を見る
              </Button>
            }
          />
        </Paper>
      ) : (
        <Stack spacing={2}>
          {applications.map(app => (
            <Card key={app.id} variant="outlined">
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="flex-start" flexWrap="wrap" gap={1}>
                  <Box sx={{ minWidth: 0, flex: 1 }}>
                    <Typography variant="h6" fontWeight="bold">
                      {app.company_name}
                    </Typography>
                    <Typography variant="body2" color="text.secondary">
                      {app.company_industry}
                    </Typography>
                    {app.applied_at && (
                      <Typography variant="caption" color="text.secondary">
                        応募日: {formatDate(app.applied_at)}
                      </Typography>
                    )}
                  </Box>
                  <Chip
                    // 色だけでなく字形と文字でも状態を示す（#2218）
                    icon={<StatusIcon status={app.status} />}
                    label={STATUS_LABELS[app.status] || app.status}
                    color={STATUS_COLORS[app.status] || 'default'}
                    size="small"
                    sx={{ flexShrink: 0 }}
                  />
                </Stack>

                <Box mt={1}>
                  {app.interviews && app.interviews.length > 0 && (
                    <InterviewSchedule companyName={app.company_name} interviews={app.interviews} />
                  )}
                  {app.notes && (
                    <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                      {app.notes}
                    </Typography>
                  )}
                  {!isTerminalStatus(app.status) && (
                    userNextStatuses(app.status).length > 0 ? (
                      <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                        {userNextStatuses(app.status).filter(isFinalStatus).map(status => (
                          <Button
                            key={status}
                            size="small"
                            variant={status === 'accepted' ? 'contained' : 'outlined'}
                            color={status === 'accepted' ? 'primary' : 'inherit'}
                            onClick={() => setConfirming({ app, status })}
                            sx={{ minHeight: 44 }}
                          >
                            {FINAL_ACTIONS[status].button}
                          </Button>
                        ))}
                      </Stack>
                    ) : (
                      <Typography variant="caption" color="text.secondary">
                        選考結果の反映待ちです（担当者が更新します）
                      </Typography>
                    )
                  )}
                </Box>
              </CardContent>
            </Card>
          ))}
        </Stack>
      )}

      <ResumeShareManagement />

      {confirming && (
        <Dialog open onClose={() => !saving && setConfirming(null)} aria-labelledby="application-final-title">
          <DialogTitle id="application-final-title">
            {FINAL_ACTIONS[confirming.status].title(confirming.app.company_name)}
          </DialogTitle>
          <DialogContent>
            <DialogContentText>{FINAL_ACTIONS[confirming.status].body}</DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setConfirming(null)} disabled={saving}>
              やめる
            </Button>
            <Button variant="contained" onClick={() => void saveFinal(confirming)} disabled={saving}>
              {FINAL_ACTIONS[confirming.status].confirm}
            </Button>
          </DialogActions>
        </Dialog>
      )}

      <Snackbar
        open={snackbar.open}
        autoHideDuration={SNACKBAR_AUTO_HIDE_MS}
        onClose={() => setSnackbar(prev => ({ ...prev, open: false }))}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
        sx={ABOVE_BOTTOM_NAV_SX}
      >
        {snackbar.severity === 'error' ? (
          <ErrorAlert error={snackbar.message} onClose={() => setSnackbar(prev => ({ ...prev, open: false }))} sx={{ mb: 0 }} />
        ) : (
          <Alert role="alert" severity="success" onClose={() => setSnackbar(prev => ({ ...prev, open: false }))}>
            {snackbar.message}
          </Alert>
        )}
      </Snackbar>
      <BottomNavSpacer />
    </Box>
  )
}

export default function PageContent() {
  return (
    <Suspense fallback={<ApplicationsLoading />}>
      <ApplicationsContent />
    </Suspense>
  )
}
