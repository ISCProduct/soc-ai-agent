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
  Select,
  MenuItem,
  FormControl,
  InputLabel,
  Snackbar,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { Edit, Check, VideoCall } from '@mui/icons-material'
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
  nextActionLabel,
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

function ApplicationsContent() {
  const router = useRouter()

  const [applications, setApplications] = useState<Application[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [editStatus, setEditStatus] = useState('')
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [confirmError, setConfirmError] = useState<string | undefined>()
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

  const startEdit = (app: Application) => {
    setEditingId(app.id)
    // 辞退・内定承諾は戻せないため、初期は未選択にして意図して選ばせる（SOCAIAGENT-1009）
    setEditStatus('')
  }

  const cancelEdit = () => {
    setEditingId(null)
    setEditStatus('')
    setConfirmOpen(false)
    setConfirmError(undefined)
  }

  // 確定ボタンの名前は選んだ内容にする
  const confirmButtonLabel = (status: string) =>
    status === 'withdrawn' ? '辞退を確定する' : status === 'accepted' ? '内定を承諾する' : '確定する'

  const saveEdit = async (appId: number) => {
    setSaving(true)
    setConfirmError(undefined)
    try {
      const res = await fetch(`/api/applications/${appId}`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getUserFetchHeaders(),
        },
        body: JSON.stringify({ status: editStatus }),
      })
      if (!res.ok) {
        let message = '応募状況の更新に失敗しました'
        try {
          const body = await res.json()
          if (body?.error) message = body.error
        } catch { /* ignore parse error */ }
        throw new Error(message)
      }
      setApplications(prev =>
        prev.map(a => (a.id === appId ? { ...a, status: editStatus } : a))
      )
      setSnackbar({ open: true, message: '応募状況を更新しました', severity: 'success' })
      cancelEdit()
    } catch (e) {
      // 失敗はダイアログを閉じず、その中に理由を出す
      setConfirmError(e instanceof Error ? e.message : '応募状況の更新に失敗しました')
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
                    <Typography variant="h6" component="h2" fontWeight="bold">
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

                {editingId === app.id ? (
                  <Box mt={2}>
                    <FormControl fullWidth size="small" sx={{ mb: 2 }}>
                      <InputLabel id="application-edit-status-label">応募状況</InputLabel>
                      <Select
                        labelId="application-edit-status-label"
                        value={editStatus}
                        label="応募状況"
                        onChange={e => setEditStatus(e.target.value)}
                      >
                        {userNextStatuses(app.status).map(value => (
                          <MenuItem key={value} value={value}>
                            {STATUS_LABELS[value] || value}
                          </MenuItem>
                        ))}
                      </Select>
                    </FormControl>
                    <Stack direction="row" spacing={1}>
                      <Button
                        variant="contained"
                        size="small"
                        startIcon={<Check />}
                        onClick={() => setConfirmOpen(true)}
                        disabled={saving || !editStatus}
                        sx={{ minHeight: 44 }}
                      >
                        {confirmButtonLabel(editStatus)}
                      </Button>
                      <Button variant="outlined" size="small" onClick={cancelEdit} disabled={saving}>
                        キャンセル
                      </Button>
                    </Stack>
                    <ConfirmDialog
                      open={confirmOpen}
                      title={`${app.company_name}の応募状況を変更しますか`}
                      message="変更すると、この結果は自分では元に戻せません。内容を確認のうえ、確定してください。"
                      confirmLabel={confirmButtonLabel(editStatus)}
                      cancelLabel="やめる"
                      destructive={editStatus === 'withdrawn'}
                      busy={saving}
                      error={confirmError}
                      onConfirm={() => saveEdit(app.id)}
                      onCancel={() => { setConfirmOpen(false); setConfirmError(undefined) }}
                    />
                  </Box>
                ) : (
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
                        <Button
                          size="small"
                          startIcon={<Edit />}
                          onClick={() => startEdit(app)}
                        >
                          {nextActionLabel(app.status)}
                        </Button>
                      ) : (
                        <Typography variant="caption" color="text.secondary">
                          選考結果の反映待ちです（担当者が更新します）
                        </Typography>
                      )
                    )}
                  </Box>
                )}
              </CardContent>
            </Card>
          ))}
        </Stack>
      )}

      <ResumeShareManagement />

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
