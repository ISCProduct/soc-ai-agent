'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { useEffect, useState, useCallback, useRef } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import {
  Box,
  Button,
  CardActionArea,
  Chip,
  IconButton,
  Paper,
  Stack,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material'
import { useTheme } from '@mui/material/styles'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import PsychologyIcon from '@mui/icons-material/Psychology'
import dynamic from 'next/dynamic'
import { authService, User } from '@/lib/auth'
import { interviewApi, interviewSessionTitle, InterviewDetail, InterviewPlayback, InterviewSession, InterviewTrendPoint, TeacherReport } from '@/lib/interview'
import ReviewPlayer from '@/components/interview/ReviewPlayer'
import InterviewSummary from '../components/InterviewSummary'
import { VideoRetentionNote } from '@/components/interview/VideoRetentionNote'
import AxisComparison from '@/components/interview/AxisComparison'
import { parseJsonSafe } from '@/lib/interview/utils'
import {
  HISTORY_REPORT_POLL_HANG_MS,
  HISTORY_REPORT_POLL_MS,
  HISTORY_REPORT_RETRY_FAILED_MESSAGE,
  HISTORY_REPORT_STALE_MS,
  clearHistoryReportRetry,
  historyReportState,
  readHistoryReportRetry,
  writeHistoryReportRetry,
} from '../historyReport'

import { INTERVIEW_HISTORY_CONTENT_MAX_WIDTH, UI } from '@/lib/design/tokens'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { PageLoading } from '@/components/common/PageLoading'

const InterviewTrendChart = dynamic(() => import('@/components/interview/InterviewTrendChart'), {
  ssr: false,
  loading: () => (
    <PageLoading message="評価の推移を読み込み中" fullScreen={false} sx={{ height: '100%', minHeight: 0 }} />
  ),
})

const statusLabel = (s: string) => {
  if (s === 'finished') return <Chip label="完了" color="success" size="small" />
  if (s === 'in_progress') return <Chip label="進行中" color="warning" size="small" />
  return <Chip label="未開始" size="small" />
}

export default function PageContent() {
  const router = useRouter()
  const isDarkPalette = useTheme().palette.mode === 'dark'
  const reportAccent = isDarkPalette ? 'primary.light' : 'primary.dark'
  const [user, setUser] = useState<User | null>(null)
  const [sessions, setSessions] = useState<InterviewSession[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const [selectedSession, setSelectedSession] = useState<InterviewSession | null>(null)
  const [selectedDetail, setSelectedDetail] = useState<InterviewDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [trendPoints, setTrendPoints] = useState<InterviewTrendPoint[]>([])
  const [trendLimit, setTrendLimit] = useState<number>(10)
  const [trendLoading, setTrendLoading] = useState(false)
  const [listError, setListError] = useState<string | null>(null)
  const [detailError, setDetailError] = useState<string | null>(null)
  const [trendError, setTrendError] = useState<string | null>(null)
  const [playback, setPlayback] = useState<InterviewPlayback | null>(null)
  const [playbackLoading, setPlaybackLoading] = useState(false)
  const [playbackError, setPlaybackError] = useState<string | null>(null)
  const [playbackRetry, setPlaybackRetry] = useState(0)
  const [seek, setSeek] = useState<{ id: number; nonce: number } | null>(null)
  const playbackGen = useRef(0)
  // 一覧・詳細の取得の世代番号。新しい要求が出たら古い応答は捨てる（応答の到着順は要求順と限らない）
  const trendGen = useRef(0)
  const sessionsGen = useRef(0)
  const detailGen = useRef(0)
  // 同じ詳細の取り直しは、後から出した要求の応答だけを採用する
  const detailPollSeq = useRef(0)
  const detailPollInFlight = useRef(false)
  const detailPollStartedAt = useRef(0)
  const selectedSessionId = useRef<number | null>(null)
  const reportRetryStartedBySession = useRef(new Map<number, number>())
  const reportRetryingSessions = useRef(new Set<number>())
  const [reportNowMs, setReportNowMs] = useState(() => Date.now())
  const [reportRetrying, setReportRetrying] = useState(false)
  const [reportRetryError, setReportRetryError] = useState<string | null>(null)
  const [reportRetryStartedAt, setReportRetryStartedAt] = useState<number | null>(null)

  const limit = 10

  useEffect(() => {
    const storedUser = authService.getStoredUser()
    if (!storedUser) { router.replace('/login'); return }
    setUser(storedUser)
  }, [router])

  const loadSessions = useCallback(async () => {
    if (!user) return
    const gen = ++sessionsGen.current
    setLoading(true)
    setListError(null)
    try {
      const data = await interviewApi.listSessions(user.user_id, page, limit)
      if (sessionsGen.current !== gen) return
      setSessions(data.sessions)
      setTotal(data.total)
    } catch {
      if (sessionsGen.current !== gen) return
      setListError('面接履歴の取得に失敗しました')
      setSessions([])
      setTotal(0)
    } finally {
      if (sessionsGen.current === gen) setLoading(false)
    }
  }, [user, page])

  const loadTrend = useCallback(async () => {
    if (!user) return
    const gen = ++trendGen.current
    setTrendLoading(true)
    setTrendError(null)
    try {
      const points = await interviewApi.getTrend(user.user_id, trendLimit)
      if (trendGen.current === gen) setTrendPoints(points)
    } catch {
      if (trendGen.current !== gen) return
      setTrendError('トレンドの取得に失敗しました')
      setTrendPoints([])
    } finally {
      if (trendGen.current === gen) setTrendLoading(false)
    }
  }, [user, trendLimit])

  useEffect(() => { void loadSessions() }, [loadSessions])
  useEffect(() => {
    void loadTrend()
    return () => { ++trendGen.current }
  }, [loadTrend])

  useEffect(() => {
    const sessionId = selectedDetail?.session.id
    if (!sessionId) {
      setPlayback(null)
      setPlaybackError(null)
      setPlaybackLoading(false)
      return
    }
    const gen = playbackGen.current + 1
    playbackGen.current = gen
    setPlaybackLoading(true)
    setPlaybackError(null)
    void interviewApi.listPlayback(sessionId)
      .then((data) => {
        if (playbackGen.current !== gen) return
        setPlayback(data)
      })
      .catch(() => {
        if (playbackGen.current !== gen) return
        setPlayback(null)
        setPlaybackError('録画の情報を取得できませんでした')
      })
      .finally(() => {
        if (playbackGen.current === gen) setPlaybackLoading(false)
      })
  }, [selectedDetail?.session.id, playbackRetry])

  // 教員モードは職員・管理者のみ。サーバー側の開示条件(is_staff/is_admin)と揃える(#1815)
  const isTeacher = Boolean(user?.is_staff || user?.is_admin)

  const handleSelectSession = async (session: InterviewSession) => {
    setSelectedSession(session)
    selectedSessionId.current = session.id
    if (!user) return
    const gen = ++detailGen.current
    detailPollSeq.current += 1
    detailPollInFlight.current = false
    setDetailLoading(true)
    setSelectedDetail(null)
    setDetailError(null)
    setReportRetrying(reportRetryingSessions.current.has(session.id))
    setReportRetryError(null)
    const retryStarted = reportRetryStartedBySession.current.get(session.id) ?? readHistoryReportRetry(session.id)
    if (retryStarted != null) reportRetryStartedBySession.current.set(session.id, retryStarted)
    setReportRetryStartedAt(retryStarted)
    setReportNowMs(Date.now())
    try {
      const detail = await interviewApi.getDetail(session.id, user.user_id)
      if (detailGen.current !== gen) return
      setSelectedDetail(detail)
      if (detail.report) {
        reportRetryStartedBySession.current.delete(session.id)
        clearHistoryReportRetry(session.id)
        setReportRetryStartedAt(null)
      }
    } catch {
      if (detailGen.current !== gen) return
      setDetailError('面接詳細の取得に失敗しました')
    } finally {
      if (detailGen.current === gen) setDetailLoading(false)
    }
  }

  const reportState = selectedDetail
    ? historyReportState(
      selectedDetail.session,
      Boolean(selectedDetail.report),
      reportNowMs,
      reportRetryStartedAt,
    )
    : null

  useEffect(() => {
    if (!user || !selectedDetail || reportState !== 'generating') return
    const sessionId = selectedDetail.session.id
    const gen = detailGen.current
    const timer = window.setInterval(() => {
      setReportNowMs(Date.now())
      // 前の取得が終わる前に次を出すと、遅い応答がすべて捨てられる。止まり続けた取得だけは打ち切る
      if (detailPollInFlight.current) {
        if (Date.now() - detailPollStartedAt.current < HISTORY_REPORT_POLL_HANG_MS) return
        detailPollSeq.current += 1
        detailPollInFlight.current = false
      }
      detailPollInFlight.current = true
      detailPollStartedAt.current = Date.now()
      const seq = ++detailPollSeq.current
      void interviewApi.getDetail(sessionId, user.user_id)
        .then((detail) => {
          if (detailGen.current !== gen || detail.session.id !== sessionId) return
          // 期限切れや打ち切りのあとでも、届いたレポートは捨てない
          if (detailPollSeq.current !== seq && !detail.report) return
          // 先に届いたレポートを、あとから返ったレポートなしの詳細で消さない
          setSelectedDetail((current) => {
            if (current?.session.id === sessionId && current.report && !detail.report) return current
            return detail
          })
          if (detail.report) {
            reportRetryStartedBySession.current.delete(sessionId)
            clearHistoryReportRetry(sessionId)
            setReportRetryStartedAt(null)
          }
        })
        .catch(() => {
          // 次の間隔で取り直す。失敗を生成中の表示で上書きしない
        })
        .finally(() => {
          if (detailPollSeq.current === seq) detailPollInFlight.current = false
        })
    }, HISTORY_REPORT_POLL_MS)
    return () => {
      window.clearInterval(timer)
      // 生成中を抜けたあとも取得中の印が残ると、再投入後の取り直しが始まらない
      detailPollInFlight.current = false
    }
  }, [user, selectedDetail?.session.id, reportState])

  // 取り直しは10秒間隔なので、押下から10分ちょうどに失敗表示へ戻す
  useEffect(() => {
    if (reportState !== 'generating' || !selectedDetail) return
    let deadline = Number.NaN
    if (reportRetryStartedAt != null) deadline = reportRetryStartedAt + HISTORY_REPORT_STALE_MS
    else if (selectedDetail.session.ended_at) deadline = Date.parse(selectedDetail.session.ended_at) + HISTORY_REPORT_STALE_MS
    if (Number.isNaN(deadline)) return
    const timer = window.setTimeout(() => setReportNowMs(Date.now()), Math.max(0, deadline - Date.now()))
    return () => window.clearTimeout(timer)
  }, [reportState, reportRetryStartedAt, selectedDetail])

  const handleRetryReport = async () => {
    if (!user || !selectedDetail || reportRetrying) return
    const sessionId = selectedDetail.session.id
    if (reportRetryingSessions.current.has(sessionId)) return
    reportRetryingSessions.current.add(sessionId)
    setReportRetrying(true)
    setReportRetryError(null)
    // 仕様は押してから10分。応答が遅れても、起点は押下時刻にする
    const started = Date.now()
    try {
      await interviewApi.regenerateReport(sessionId, user.user_id)
      reportRetryStartedBySession.current.set(sessionId, started)
      writeHistoryReportRetry(sessionId, started)
      // 応答前に別の面接へ移って戻っていても、今見ている面接なら生成中へ切り替える
      if (selectedSessionId.current !== sessionId) return
      setReportRetryStartedAt(started)
      setReportNowMs(Date.now())
      setReportRetryError(null)
    } catch {
      if (selectedSessionId.current !== sessionId) return
      setReportRetryError(HISTORY_REPORT_RETRY_FAILED_MESSAGE)
    } finally {
      reportRetryingSessions.current.delete(sessionId)
      if (selectedSessionId.current === sessionId) setReportRetrying(false)
    }
  }

  const totalPages = Math.ceil(total / limit)

  return (
    <Box sx={{ minHeight: 'var(--student-content-height, 100dvh)', bgcolor: UI.paper }}>
      {/* Header */}
      <Box component="header" sx={{ py: 2, bgcolor: UI.field, borderBottom: `1px solid ${UI.ruleSoft}` }}>
        <Box sx={{ maxWidth: INTERVIEW_HISTORY_CONTENT_MAX_WIDTH, mx: 'auto', width: '100%', px: { xs: 2, md: 4 } }}>
          <Box data-testid="history-header-row" sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', width: '100%' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
              <Box sx={{ color: UI.mark }}><PsychologyIcon sx={{ fontSize: 32 }} /></Box>
              <Typography component="h1" sx={{ fontWeight: 700, fontSize: { xs: 16, sm: 20 }, color: UI.ink }}>面接履歴</Typography>
              {isTeacher && (
                <Chip label="教員モード" color="primary" size="small" sx={{ fontWeight: 700, ml: 1 }} />
              )}
            </Box>
            {/* 既定の40x40ではモバイルのタップ領域が足りない（#1481） */}
            <IconButton onClick={() => router.push('/interview')} aria-label="面接画面へ戻る" sx={{ bgcolor: UI.tint, color: UI.inkSoft }}>
              <ArrowBackIcon />
            </IconButton>
          </Box>
        </Box>
      </Box>

      {/* Trend chart */}
      <Box sx={{ maxWidth: INTERVIEW_HISTORY_CONTENT_MAX_WIDTH, mx: 'auto', px: { xs: 2, md: 4 }, pt: { xs: 2, md: 4 }, pb: 0 }}>
        <Paper elevation={0} sx={{ p: { xs: 2, md: 3 }, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 2 }} flexWrap="wrap" gap={1}>
            <Typography sx={{ fontWeight: 700, fontSize: 16 }}>パフォーマンストレンド</Typography>
            <ToggleButtonGroup
              value={trendLimit}
              exclusive
              onChange={(_, v) => { if (v !== null) setTrendLimit(v) }}
              size="small"
            >
              {/* size="small" の高さ37pxではモバイルのタップ領域が足りない（#1481）。高さ 44px は学生のテーマで付く。文字は本文の最小の 14px（#2214） */}
              <ToggleButton value={5} sx={{ fontSize: 14, px: 1.5 }}>直近5回</ToggleButton>
              <ToggleButton value={10} sx={{ fontSize: 14, px: 1.5 }}>直近10回</ToggleButton>
              <ToggleButton value={0} sx={{ fontSize: 14, px: 1.5 }}>全期間</ToggleButton>
            </ToggleButtonGroup>
          </Stack>
          {trendLoading ? (
            <PageLoading message="評価の推移を読み込み中" fullScreen={false} sx={{ minHeight: { xs: 180, md: 240 } }} />
          ) : trendError ? (
            <ErrorState title={trendError} onRetry={() => void loadTrend()} retryLabel="再試行" />
          ) : trendPoints.length === 0 ? (
            <Typography color="text.secondary" fontSize={14} sx={{ py: 3, textAlign: 'center' }}>
              完了した面接がないためトレンドを表示できません。
            </Typography>
          ) : (
            <Box sx={{ height: { xs: 180, md: 240 } }}>
              <InterviewTrendChart points={trendPoints} />
            </Box>
          )}
        </Paper>
        {!trendLoading && !trendError ? <AxisComparison points={trendPoints} /> : null}
      </Box>

      <Box sx={{ display: 'flex', maxWidth: INTERVIEW_HISTORY_CONTENT_MAX_WIDTH, mx: 'auto', p: { xs: 2, md: 4 }, gap: 3, flexDirection: { xs: 'column', md: 'row' }, alignItems: 'flex-start' }}>
        {/* Session list */}
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="h6" component="h2" sx={{ fontWeight: 700, mb: 2 }}>練習の一覧</Typography>
          <VideoRetentionNote />
          {loading ? (
            <ListSkeleton rows={3} label="面接履歴を読み込み中" />
          ) : listError ? (
            <ErrorState title={listError} onRetry={() => void loadSessions()} retryLabel="再試行" />
          ) : sessions.length === 0 ? (
            <Paper elevation={0} sx={{ border: `1px solid ${UI.ruleSoft}`, borderRadius: 2 }}>
              <EmptyState
                title="まだ面接の練習記録がありません"
                description="AI面接で練習すると、回答の振り返りとスコアの推移がここに残ります。"
                action={<Button variant="contained" onClick={() => router.push('/interview')}>AI面接を始める</Button>}
              />
            </Paper>
          ) : (
            <Stack spacing={1.5}>
              {sessions.map(s => (
                <Paper
                  key={s.id}
                  elevation={0}
                  sx={{
                    borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, overflow: 'hidden',
                    borderColor: selectedDetail?.session.id === s.id ? UI.mark : UI.ruleSoft,
                    bgcolor: selectedDetail?.session.id === s.id ? `color-mix(in srgb, ${UI.mark} 2%, transparent)` : UI.field,
                    '&:hover': { borderColor: UI.mark, bgcolor: `color-mix(in srgb, ${UI.mark} 2%, transparent)` },
                    transition: 'all 0.15s',
                  }}
                >
                  {/* 余白はボタン側に置く。波紋が角丸からはみ出さないよう Paper で切る。フォーカスの枠はテーマ側で内側に描く */}
                  <CardActionArea
                    onClick={() => handleSelectSession(s)}
                    aria-current={selectedDetail?.session.id === s.id ? 'true' : undefined}
                    sx={{ p: 2.5 }}
                  >
                    <Stack direction="row" justifyContent="space-between" alignItems="flex-start">
                      <Box>
                        <Stack direction="row" spacing={1} alignItems="center" sx={{ mb: 0.5 }}>
                          {/* 内部の ID ではなく、企業名・職種で見分ける（SOCAIAGENT-1017） */}
                          <Typography sx={{ fontWeight: 600, fontSize: 15 }}>
                            {interviewSessionTitle(s)}
                          </Typography>
                          {statusLabel(s.status)}
                        </Stack>
                        <Typography variant="body2" color="text.secondary">
                          {s.started_at
                            ? formatDateTime(s.started_at, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Tokyo' })
                            : formatDateTime(s.created_at, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Tokyo' })}
                        </Typography>
                      </Box>
                      {/* 推定コスト（運用費）は学生に見せない（SOCAIAGENT-1017）。集計は管理画面で見る */}
                    </Stack>
                  </CardActionArea>
                </Paper>
              ))}
            </Stack>
          )}

          {/* Pagination */}
          {totalPages > 1 && (
            <Stack direction="row" spacing={1} justifyContent="center" sx={{ mt: 3 }}>
              <Button size="small" disabled={page === 1} onClick={() => setPage(p => p - 1)}>前へ</Button>
              <Typography sx={{ lineHeight: '32px', fontSize: 13, color: UI.inkFaint }}>{page} / {totalPages}</Typography>
              <Button size="small" disabled={page >= totalPages} onClick={() => setPage(p => p + 1)}>次へ</Button>
            </Stack>
          )}
        </Box>

        {/* Detail panel */}
        <Box sx={{ width: { xs: '100%', md: 420 }, flexShrink: 0 }}>
          <Typography variant="h6" component="h2" sx={{ fontWeight: 700, mb: 2 }}>詳細・レポート</Typography>
          {detailLoading ? (
            <PageLoading message="面接の詳細を読み込み中" fullScreen={false} />
          ) : detailError ? (
            <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
              <ErrorState title={detailError} onRetry={selectedSession ? () => void handleSelectSession(selectedSession) : undefined} />
            </Paper>
          ) : !selectedDetail ? (
            <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
              <Typography color="text.secondary" fontSize={14}>一覧から練習を選ぶと詳細が表示されます。</Typography>
            </Paper>
          ) : (
            <Stack spacing={2}>
              {/* Report */}
              <ReviewPlayer
                sessionId={selectedDetail.session.id}
                playback={playback}
                loading={playbackLoading}
                error={playbackError}
                onRetry={() => setPlaybackRetry((current) => current + 1)}
                seekUtteranceId={seek?.id ?? null}
                seekNonce={seek?.nonce ?? 0}
              />
              {selectedDetail.report ? (
                <>
                  <InterviewSummary
                    report={selectedDetail.report}
                    utterances={selectedDetail.utterances}
                    userId={user?.user_id}
                    theme="light"
                    onPlayEvidence={playback?.videos?.some((video) => video.status === 'done')
                      ? (utteranceId) => setSeek({ id: utteranceId, nonce: Date.now() })
                      : undefined}
                  />

                  {/* 教員用レポートパネル。開示判定はサーバー側（実ロールで teacher_report_json
                      自体を除去する）。ここで保存済み利用者情報を見て再判定すると、昇格直後など
                      localStorage が古いときにサーバーが返したレポートを隠してしまう。 */}
                  {(() => {
                    const tr: TeacherReport | null = parseJsonSafe(selectedDetail.report?.teacher_report_json) as TeacherReport | null
                    if (!tr) return null
                    return (
                      // 総評・指導ポイント・根拠もAIの生成文なので、同じく根で折り返す（#1863）
                      <Paper elevation={0} sx={{
                        p: 2.5, borderRadius: 2, border: 2, borderColor: 'primary.main',
                        bgcolor: isDarkPalette ? 'background.paper' : UI.markTint,
                        color: 'text.primary', overflowWrap: 'anywhere',
                      }}>
                        <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1.5 }}>
                          <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: 'primary.main' }} />
                          <Typography sx={{ fontWeight: 700, color: reportAccent, fontSize: 14 }}>教員用詳細レポート</Typography>
                        </Stack>
                        {tr.overall_comment && (
                          <Box sx={{ mb: 1.5 }}>
                            <Typography variant="caption" sx={{ fontWeight: 700, color: reportAccent, display: 'block', mb: 0.5 }}>総評</Typography>
                            <Typography variant="body2" sx={{ lineHeight: 1.7 }}>{tr.overall_comment}</Typography>
                          </Box>
                        )}
                        {tr.coaching_points?.length > 0 && (
                          <Box sx={{ mb: 1.5 }}>
                            <Typography variant="caption" sx={{ fontWeight: 700, color: reportAccent, display: 'block', mb: 0.5 }}>指導ポイント</Typography>
                            <Stack spacing={0.5}>
                              {tr.coaching_points.map((p, i) => (
                                <Typography key={i} variant="body2" sx={{ pl: 1 }}>・{p}</Typography>
                              ))}
                            </Stack>
                          </Box>
                        )}
                        {tr.next_steps?.length > 0 && (
                          <Box sx={{ mb: 1.5 }}>
                            <Typography variant="caption" sx={{ fontWeight: 700, color: reportAccent, display: 'block', mb: 0.5 }}>次回に向けた課題</Typography>
                            <Stack spacing={0.5}>
                              {tr.next_steps.map((s, i) => (
                                <Typography key={i} variant="body2" sx={{ pl: 1 }}>・{s}</Typography>
                              ))}
                            </Stack>
                          </Box>
                        )}
                        {/* 実発話と照合できなかった根拠は空文字で保存される(#1527)。
                            ラベルだけが残らないよう中身のある項目に絞り、全部空なら
                            「破棄された」ことを明示する。黙って消すと、教員には
                            機能が動いていないのか根拠が無かったのか区別できない。 */}
                        {tr.detailed_evidence && Object.keys(tr.detailed_evidence).length > 0 && (
                          <Box>
                            <Typography variant="caption" sx={{ fontWeight: 700, color: reportAccent, display: 'block', mb: 0.5 }}>評価根拠（詳細）</Typography>
                            <Stack spacing={0.5}>
                              {Object.values(tr.detailed_evidence).some((v) => v) ? (
                                Object.entries(tr.detailed_evidence).filter(([, v]) => v).map(([k, v]) => (
                                  <Box key={k}>
                                    <Typography variant="caption" sx={{ fontWeight: 700, color: reportAccent }}>{k}: </Typography>
                                    <Typography variant="caption">{v}</Typography>
                                  </Box>
                                ))
                              ) : (
                                <Typography variant="caption" color="text.secondary">
                                  実発話と照合できた根拠はありませんでした（照合できない根拠は破棄されます）
                                </Typography>
                              )}
                            </Stack>
                          </Box>
                        )}
                      </Paper>
                    )
                  })()}
                </>
              ) : (
                <Paper elevation={0} sx={{ p: 2.5, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
                  {reportState === 'failed' ? (
                    <Stack spacing={1.5}>
                      <Typography variant="body2" color="text.secondary" role="alert">
                        レポートを作れませんでした
                      </Typography>
                      <Button
                        variant="contained"
                        onClick={() => void handleRetryReport()}
                        disabled={reportRetrying}
                        sx={{ alignSelf: 'flex-start', minHeight: 44 }}
                      >
                        もう一度作る
                      </Button>
                      {reportRetryError && (
                        <Typography variant="body2" color="text.secondary" role="alert">
                          {reportRetryError}
                        </Typography>
                      )}
                    </Stack>
                  ) : (
                    <Typography variant="body2" color="text.secondary" role="status">
                      {reportState === 'generating' ? 'レポートを生成中です...' : 'レポートは面接終了後に生成されます。'}
                    </Typography>
                  )}
                </Paper>
              )}

              {/* Utterances */}
              {selectedDetail.utterances.length > 0 && (
                <Paper elevation={0} sx={{ p: 2.5, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
                  <Typography sx={{ fontWeight: 700, mb: 1.5 }}>発話ログ</Typography>
                  <Stack spacing={1} sx={{ maxHeight: 320, overflowY: 'auto' }}>
                    {selectedDetail.utterances.map((u, i) => (
                      <Box key={i} sx={{ display: 'flex', flexDirection: 'column', alignItems: u.role === 'ai' ? 'flex-start' : 'flex-end' }}>
                        <Typography sx={{ fontSize: 10, fontWeight: 700, color: u.role === 'ai' ? UI.inkFaint : UI.mark, mb: 0.3 }}>
                          {u.role === 'ai' ? '面接官AI' : 'あなた'}
                        </Typography>
                        <Box sx={{ bgcolor: u.role === 'ai' ? UI.tint : `color-mix(in srgb, ${UI.mark} 8%, transparent)`, px: 1.5, py: 0.8, borderRadius: 1.5, maxWidth: '90%' }}>
                          <Typography variant="body2" sx={{ color: UI.ink, lineHeight: 1.6 }}>{u.text}</Typography>
                        </Box>
                      </Box>
                    ))}
                  </Stack>
                </Paper>
              )}
            </Stack>
          )}
        </Box>
      </Box>
    </Box>
  )
}
