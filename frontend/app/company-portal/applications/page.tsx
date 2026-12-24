'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { formatDate as formatLocaleDate } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import {
  Alert,
  AlertTitle,
  Box,
  Button,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { PageLoading } from '@/components/common/PageLoading'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { PipelineBand, pipelineTotal } from '@/components/company-portal/PipelineBand'
import { useCompanyPortalAuth } from '@/lib/company/use-company-portal-auth'
import { CompanyPortalAuthError } from '@/components/company-portal/CompanyPortalAuthError'
import {
  ALLOWED_TRANSITIONS,
  companyApplicationService,
  statusLabel,
  type ApplicationListItem,
} from '@/lib/company/applications'
import { applicationMark } from '@/lib/company/marks'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { SelectionBoard } from '@/components/company-portal/SelectionBoard'
import { SharedResumeDialog } from '@/components/resume-sharing/SharedResumeDialog'
import { InterviewDialog } from '@/components/company-portal/InterviewDialog'
import { SchedulingDialog } from '@/components/company-portal/SchedulingDialog'
import { RejectDialog } from '@/components/company-portal/RejectDialog'
import {
  INTERVIEW_STAGES,
  SELECTION_STAGE_LABELS,
  formatInterviewAt,
  isResultUndisclosed,
  toSelectionStage,
  type InterviewStage,
  type SelectionStage,
} from '@/lib/selection-interview'

const PAGE_SIZE = 30

type View = 'list' | 'board'

// 不合格の操作は、ボードの「不合格」（選考ステップ）と一覧の「不採用」（選考ステータス）の2つの入口がある。
// どちらも選考ステータスが不採用になり、公開日時のルールは同じ（SOCAIAGENT-911）。
type Rejecting = { item: ApplicationListItem; via: 'stage' | 'status' }

function defaultInterviewStage(item: ApplicationListItem): InterviewStage {
  const stage = toSelectionStage(item.selection_stage)
  return INTERVIEW_STAGES.find((s) => s === stage) ?? 'first'
}

function formatDate(value?: string): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return '—'
  return formatLocaleDate(d)
}

export default function CompanyPortalApplicationsPage() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [isOwner, setIsOwner] = useState(false)
  const [items, setItems] = useState<ApplicationListItem[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [status, setStatus] = useState('')
  const [counts, setCounts] = useState<Record<string, number>>({})
  // 操作（ステータス変更など）の失敗。一覧は消さない
  const [error, setError] = useState('')
  // 一覧の取得の失敗（SOCAIAGENT-1015）。このときは「応募はまだありません」も古い一覧も出さず、再読み込みだけを出す
  const [loadError, setLoadError] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [updatingId, setUpdatingId] = useState<number | null>(null)
  const [view, setView] = useState<View>('list')
  const [resumeApplication, setResumeApplication] = useState<number | null>(null)
  const [rejecting, setRejecting] = useState<Rejecting | null>(null)
  const [offering, setOffering] = useState<ApplicationListItem | null>(null)
  const [offerError, setOfferError] = useState('')
  const [scheduling, setScheduling] = useState<ApplicationListItem | null>(null)
  // カレンダーの空き時間からの日程調整（SOCAIAGENT-923）
  const [autoScheduling, setAutoScheduling] = useState<ApplicationListItem | null>(null)
  const [myUserId, setMyUserId] = useState<number | null>(null)
  const [notice, setNotice] = useState('')
  const requestSeq = useRef(0)

  const loadCounts = useCallback(async () => {
    try {
      const dashboard = await companyApplicationService.fetchDashboard()
      setCounts(dashboard.status_counts ?? {})
    } catch {
      // 帯が取れなくても一覧は使える。
    }
  }, [])

  const load = useCallback(async (nextOffset: number, nextStatus: string) => {
    const seq = ++requestSeq.current
    try {
      const res = await companyApplicationService.list({
        status: nextStatus || undefined,
        limit: PAGE_SIZE,
        offset: nextOffset,
      })
      if (seq !== requestSeq.current) return
      setItems(res.applications ?? [])
      setTotal(res.total)
      setLoadError('')
      // 取り直せたら、前の操作の失敗も消す（今までどおり）
      setError('')
    } catch (e) {
      if (seq !== requestSeq.current) return
      setLoadError((e instanceof Error && e.message) || '時間をおいて再読み込みしてください。')
    }
  }, [])

  const auth = useCompanyPortalAuth()
  const me = auth.status === 'ready' ? auth.me : null

  const retryLoad = async () => {
    setRetrying(true)
    try {
      await load(offset, status)
    } finally {
      setRetrying(false)
    }
  }

  useEffect(() => {
    if (!me) return
    const initial = new URLSearchParams(window.location.search).get('status') ?? ''
    setStatus(initial)
    // 選考ステータスの変更は owner のみ。サーバー側でも弾くが、操作できないものを見せない。
    setIsOwner(me.role === 'owner')
    setMyUserId(me.company_user_id)
    // 一覧取得の失敗は load / loadCounts が各自で受けるので、認証とは切り離されている
    void Promise.all([load(0, initial), loadCounts()]).finally(() => setLoading(false))
  }, [me, load, loadCounts])

  const onChangeStatus = async (item: ApplicationListItem, next: string) => {
    if (next === 'rejected') {
      setRejecting({ item, via: 'status' })
      return
    }
    // 内定は学生に通知が届き、画面から戻せない（offered の遷移先は無い）ので確認を挟む（SOCAIAGENT-1007）。
    if (next === 'offered') {
      setOfferError('')
      setOffering(item)
      return
    }
    setUpdatingId(item.id)
    try {
      await companyApplicationService.updateStatus(item.id, next)
      await Promise.all([load(offset, status), loadCounts()])
    } catch (e) {
      setError(e instanceof Error ? e.message : '更新できませんでした')
    } finally {
      setUpdatingId(null)
    }
  }

  // 内定にする。失敗はダイアログの中に出し、開いたままにする。
  const onOffer = async (item: ApplicationListItem) => {
    setOfferError('')
    try {
      await companyApplicationService.updateStatus(item.id, 'offered')
    } catch (e) {
      setOfferError(e instanceof Error ? e.message : '更新できませんでした')
      return
    }
    setOffering(null)
    setError('')
    setNotice(`${item.student_name || '非公開の学生'}を内定にしました。学生に通知が届きます。`)
    await Promise.all([load(offset, status), loadCounts()])
  }

  // 不合格にする。失敗はダイアログの中に出すので、ここでは投げ直す。
  const onReject = async ({ item, via }: Rejecting, resultDiscloseAt: string) => {
    if (via === 'stage') {
      await companyApplicationService.updateStage(item.id, 'rejected', resultDiscloseAt)
    } else {
      await companyApplicationService.updateStatus(item.id, 'rejected', { resultDiscloseAt })
    }
    setRejecting(null)
    setError('')
    const label = item.student_name || '非公開の学生'
    setNotice(
      isResultUndisclosed(resultDiscloseAt, new Date())
        ? `${label}を不合格にしました。学生には公開日時に結果が届きます。`
        : `${label}を不合格にし、学生に結果を通知しました。`,
    )
    await Promise.all([load(offset, status), loadCounts()])
  }

  // 選考ステップを進める（SOCAIAGENT-911）。進めるときは選考ステータスを書き換えない。
  const onMoveStage = async (item: ApplicationListItem, next: SelectionStage) => {
    setUpdatingId(item.id)
    setNotice('')
    setError('')
    try {
      await companyApplicationService.updateStage(item.id, next)
      setNotice(`${item.student_name || '非公開の学生'}を${SELECTION_STAGE_LABELS[next]}にしました`)
      // load は失敗しても例外を投げず、自分でエラーを出す。その表示を後から消さない。
      await load(offset, status)
    } catch (e) {
      setError(e instanceof Error ? e.message : '更新できませんでした')
    } finally {
      setUpdatingId(null)
    }
  }

  if (auth.status === 'error') {
    return (
      <PageContainer maxWidth={1080}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          応募者
        </Typography>
        <CompanyPortalAuthError message={auth.message} retry={auth.retry} />
      </PageContainer>
    )
  }

  if (auth.status === 'loading' || loading) {
    return (
      <PageContainer maxWidth={1080}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          応募者
        </Typography>
        <ListSkeleton rows={3} label="応募者を読み込み中" />
      </PageContainer>
    )
  }

  return (
    <PageContainer maxWidth={1080}>
      <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 1 }}>
        応募者
      </Typography>
      <Typography variant="body1" color="text.secondary" sx={{ mb: 2 }}>
        段階を選ぶと、その状態で止まっている応募だけを表示します。
      </Typography>

      {error && (
        <Alert severity="error" sx={{ mb: 2 }}>
          {error}
        </Alert>
      )}
      {notice && (
        <Alert severity="success" sx={{ mb: 2 }} role="status">
          {notice}
        </Alert>
      )}
      {loadError && (
        <Alert
          severity="error"
          sx={{ mb: 2 }}
          action={
            <Button color="inherit" size="small" disabled={retrying} onClick={() => void retryLoad()}>
              再読み込み
            </Button>
          }
        >
          <AlertTitle>応募を取得できませんでした</AlertTitle>
          <span>{loadError}</span>
        </Alert>
      )}

      <ToggleButtonGroup
        exclusive
        value={view}
        onChange={(_, next: View | null) => next && setView(next)}
        aria-label="表示の切り替え"
        sx={{ mb: 2 }}
      >
        <ToggleButton value="list" sx={{ minHeight: 44, px: 2 }}>
          一覧
        </ToggleButton>
        <ToggleButton value="board" sx={{ minHeight: 44, px: 2 }}>
          選考ボード
        </ToggleButton>
      </ToggleButtonGroup>

      {(pipelineTotal(counts) > 0 || status) && (
        <PipelineBand
          counts={counts}
          selected={status}
          onSelect={(next) => {
            setStatus(next)
            setOffset(0)
            void load(0, next)
          }}
        />
      )}

      {/* 取得に失敗したときは「応募はまだありません」と誤解させない。古い一覧も出さない */}
      {loadError ? null : items.length === 0 && status ? (
        <Paper
          elevation={0}
          sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px' }}
        >
          <EmptyState
            title="この段階の応募はありません"
            description="別の段階を選ぶと一覧が切り替わります。"
            titleComponent="h2"
          />
        </Paper>
      ) : items.length === 0 ? (
        <Paper
          elevation={0}
          sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px' }}
        >
          <EmptyState
            title="応募はまだありません"
            description="公開中の求人がないと応募は発生しません。求人を用意するか、学生を探してみてください。"
            titleComponent="h2"
            action={
              <Stack direction="row" spacing={1} justifyContent="center">
                <Button variant="contained" onClick={() => router.push('/company-portal/jobs')}>
                  求人を作る
                </Button>
                <Button variant="outlined" onClick={() => router.push('/company-portal/students')}>
                  学生を探す
                </Button>
              </Stack>
            }
          />
        </Paper>
      ) : view === 'board' && items.some((item) => item.selection_stage === undefined) ? (
        <Alert severity="error">
          選考ステップを取得できませんでした。時間をおいて再読み込みしてください。一覧表示は使えます。
        </Alert>
      ) : view === 'board' ? (
        <SelectionBoard
          items={items}
          isOwner={isOwner}
          busyId={updatingId}
          onMove={(item, next) => void onMoveStage(item, next)}
          onReject={(item) => setRejecting({ item, via: 'stage' })}
          onSchedule={setScheduling}
          onAutoSchedule={setAutoScheduling}
        />
      ) : (
        <Paper
          elevation={0}
          sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px', overflowX: 'auto' }}
        >
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>応募者</TableCell>
                <TableCell>ステータス</TableCell>
                <TableCell>選考ステップ</TableCell>
                <TableCell>応募日</TableCell>
                <TableCell>最終更新</TableCell>
                {isOwner && <TableCell>次の操作</TableCell>}
              </TableRow>
            </TableHead>
            <TableBody>
              {items.map((item) => {
                const nexts = ALLOWED_TRANSITIONS[item.status] ?? []
                return (
                  <TableRow key={item.id} hover>
                    <TableCell>
                      {item.student_name ? (
                        <Button
                          size="small"
                          onClick={() => router.push(`/company-portal/students/${item.user_id}`)}
                        >
                          {item.student_name}
                        </Button>
                      ) : (
                        <Typography variant="body2" color="text.secondary">
                          非公開の学生
                        </Typography>
                      )}
                      <Button size="small" aria-label={`${item.student_name || `応募番号${item.id}の学生`}の履歴書を見る`}
                        onClick={() => setResumeApplication(item.id)}>履歴書を見る</Button>
                    </TableCell>
                    <TableCell>
                      <MarkLabel {...applicationMark(item.status)} />
                      {item.status === 'rejected' && isResultUndisclosed(item.result_disclose_at, new Date()) && (
                        <Typography variant="caption" component="p" color="text.secondary">
                          学生への公開：{formatInterviewAt(item.result_disclose_at ?? '')}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell>
                      {item.selection_stage === undefined ? '—' : SELECTION_STAGE_LABELS[toSelectionStage(item.selection_stage)]}
                    </TableCell>
                    <TableCell>{formatDate(item.applied_at)}</TableCell>
                    <TableCell>{formatDate(item.status_updated_at)}</TableCell>
                    {isOwner && (
                      <TableCell>
                        {nexts.length === 0 ? (
                          <Typography variant="caption" color="text.secondary">
                            —
                          </Typography>
                        ) : (
                          <Stack direction="row" spacing={1}>
                            {nexts.map((next) => (
                              <Button
                                key={next}
                                size="small"
                                variant="outlined"
                                disabled={updatingId === item.id}
                                onClick={() => void onChangeStatus(item, next)}
                              >
                                {statusLabel(next)}
                              </Button>
                            ))}
                          </Stack>
                        )}
                      </TableCell>
                    )}
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </Paper>
      )}

      {!loadError && total > PAGE_SIZE && (
        <Box sx={{ mt: 2, display: 'flex', gap: 1, alignItems: 'center' }}>
          <Button
            size="small"
            disabled={offset === 0}
            onClick={() => {
              const next = Math.max(offset - PAGE_SIZE, 0)
              setOffset(next)
              void load(next, status)
            }}
          >
            前へ
          </Button>
          <Typography variant="body2" color="text.secondary">
            {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} / {total}
          </Typography>
          <Button
            size="small"
            disabled={offset + PAGE_SIZE >= total}
            onClick={() => {
              const next = offset + PAGE_SIZE
              setOffset(next)
              void load(next, status)
            }}
          >
            次へ
          </Button>
        </Box>
      )}

      {resumeApplication !== null && (
        <SharedResumeDialog scope="applications" id={resumeApplication} onClose={() => setResumeApplication(null)} />
      )}
      {rejecting && (
        <RejectDialog
          key={rejecting.item.id}
          open
          studentLabel={rejecting.item.student_name || '非公開の学生'}
          onClose={() => setRejecting(null)}
          onConfirm={(at) => onReject(rejecting, at)}
        />
      )}
      <ConfirmDialog
        open={offering !== null}
        title="内定を通知しますか？"
        message={`${offering?.student_name || '非公開の学生'}さんに内定を通知します。学生に通知されます。取り消せません。`}
        confirmLabel="内定を通知する"
        cancelLabel="戻る"
        destructive
        error={offerError}
        onConfirm={() => (offering ? onOffer(offering) : undefined)}
        onCancel={() => setOffering(null)}
      />
      {autoScheduling && (
        <SchedulingDialog
          key={autoScheduling.id}
          applicationId={autoScheduling.id}
          studentLabel={autoScheduling.student_name || '非公開の学生'}
          defaultStage={defaultInterviewStage(autoScheduling)}
          myUserId={myUserId}
          onClose={() => setAutoScheduling(null)}
          onCreated={(req) => {
            setAutoScheduling(null)
            setNotice(`面接の候補を ${req.slots.length} 件作り、学生に知らせました。学生が選ぶと面接が確定し、カレンダーに予定が入ります。`)
          }}
        />
      )}
      {scheduling && (
        <InterviewDialog
          key={scheduling.id}
          open
          studentLabel={scheduling.student_name || '非公開の学生'}
          defaultStage={defaultInterviewStage(scheduling)}
          onClose={() => setScheduling(null)}
          onSubmit={async (input) => {
            await companyApplicationService.createInterview(scheduling.id, input)
            setScheduling(null)
            setNotice('面接を設定しました。学生の選考管理画面に参加ボタンが表示されます。')
            await load(offset, status)
          }}
        />
      )}
    </PageContainer>
  )
}
