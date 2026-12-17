'use client'

import { useEffect, useState } from 'react'
import { formatDate as formatLocaleDate } from '@/lib/i18n/format'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import Link from 'next/link'
import {
  Box,
  Button,
  Chip,
  Collapse,
  Divider,
  IconButton,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import ExpandLessIcon from '@mui/icons-material/ExpandLess'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import { authService } from '@/lib/auth'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel, AdminPanelBody } from '@/components/admin/AdminPanel'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ErrorState } from '@/components/common/ErrorState'
import { Alert } from '@/components/common/Alert'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { AdminListCard } from '@/components/admin/AdminListCard'
import { StatusBadge } from '@/components/admin/StatusBadge'
import { isCompanyUnpublished } from '@/lib/company/draft'
import { withStableKeys } from '@/lib/list-keys'
import styles from './page-content.module.css'

type JobPosition = {
  id: number
  company_id: number
  title: string
  description?: string
  employment_type?: string
  work_location?: string
  remote_option?: boolean
  min_salary?: number
  max_salary?: number
  required_skills?: string
  preferred_skills?: string
  data_status?: string
  created_at?: string
  company?: {
    id: number
    name: string
    source_url?: string
    source_type?: string
    source_fetched_at?: string
    is_provisional?: boolean
    data_status?: string
  }
  job_category?: { id: number; name: string }
}

/** 1回に取得する件数。一覧APIは100件で頭打ちなので、続きは offset をずらして足す */
const POSITIONS_PAGE_SIZE = 100

const formatDate = (dateStr?: string) => {
  if (!dateStr) return null
  return formatLocaleDate(dateStr, {
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit',
  })
}

const parsedSkills = (json?: string): string[] => {
  if (!json) return []
  try {
    const parsed = JSON.parse(json)
    if (Array.isArray(parsed)) return parsed.map(String)
  } catch {}
  return json.split(/[,、]/).map((s) => s.trim()).filter(Boolean)
}

function JobPositionCard({
  position,
  isPlatform,
  onPublish,
  onReject,
}: {
  position: JobPosition
  isPlatform: boolean
  onPublish: (id: number) => void
  onReject: (id: number) => void
}) {
  const [expanded, setExpanded] = useState(false)
  const reqSkills = parsedSkills(position.required_skills)
  const prefSkills = parsedSkills(position.preferred_skills)
  const hasCrawlInfo = !!(position.company?.source_url || position.company?.source_fetched_at || position.description || position.min_salary || reqSkills.length || prefSkills.length)

  return (
    <AdminListCard>
      <Stack direction="row" alignItems="flex-start" justifyContent="space-between" spacing={1}>
        <Box flex={1} minWidth={0}>
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" sx={{ mb: 0.5 }}>
            <Typography variant="subtitle1" fontWeight="bold">
              {position.title}
            </Typography>
            <StatusBadge status={position.data_status || 'draft'} fallbackLabel="審査中" />
            {position.company?.is_provisional && (
              <Chip label="仮登録" size="small" variant="outlined" color="warning" />
            )}
            {isCompanyUnpublished(position.company) && (
              <Chip label="企業未公開" size="small" variant="outlined" color="warning" />
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {position.company?.name || `企業ID ${position.company_id}`}
            {position.job_category?.name ? ` / ${position.job_category.name}` : ''}
            {position.employment_type ? ` / ${position.employment_type}` : ''}
            {position.work_location ? ` / ${position.work_location}` : ''}
            {position.remote_option ? ' / リモート可' : ''}
            {position.min_salary || position.max_salary ? (
              ` / ${position.min_salary ? position.min_salary + '万' : ''}〜${position.max_salary ? position.max_salary + '万円' : ''}`
            ) : ''}
          </Typography>
          {position.created_at && (
            <Typography variant="caption" color="text.secondary">
              取得日: {formatDate(position.created_at)}
            </Typography>
          )}
        </Box>
        <Stack direction="row" alignItems="center" spacing={1} flexShrink={0}>
          {isPlatform && (position.data_status || 'draft') !== 'published' && (
            <>
              <Button
                variant="contained"
                color="success"
                size="small"
                disableElevation
                onClick={() => onPublish(position.id)}
              >
                承認
              </Button>
              {(position.data_status || 'draft') !== 'rejected' && (
                <Button
                  variant="outlined"
                  color="error"
                  size="small"
                  onClick={() => onReject(position.id)}
                >
                  却下
                </Button>
              )}
            </>
          )}
          {hasCrawlInfo && (
            <Tooltip title={expanded ? '詳細を閉じる' : 'クロール情報を表示'}>
              <IconButton size="small" onClick={() => setExpanded(!expanded)} aria-label="詳細の開閉">
                {expanded ? <ExpandLessIcon fontSize="small" /> : <ExpandMoreIcon fontSize="small" />}
              </IconButton>
            </Tooltip>
          )}
        </Stack>
      </Stack>

      <Collapse in={expanded}>
        <Divider sx={{ my: 1.5 }} />
        <Stack spacing={1.5}>
          {/* クロール元情報 */}
          {(position.company?.source_url || position.company?.source_fetched_at || position.company?.source_type) && (
            <Box>
              <Typography variant="caption" fontWeight="bold" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                クロール元情報
              </Typography>
              <Stack spacing={0.5}>
                {position.company?.source_url && (
                  <Stack direction="row" alignItems="center" spacing={0.5}>
                    <Typography variant="body2" color="text.secondary">URL:</Typography>
                    <Link
                      href={position.company.source_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className={styles.sourceLink}
                    >
                      {position.company.source_url.length > 60
                        ? position.company.source_url.slice(0, 60) + '…'
                        : position.company.source_url}
                      <OpenInNewIcon sx={{ fontSize: 13, ml: 0.25 }} />
                    </Link>
                  </Stack>
                )}
                {position.company?.source_type && (
                  <Typography variant="body2" color="text.secondary">
                    ソースタイプ: {position.company.source_type}
                  </Typography>
                )}
                {position.company?.source_fetched_at && (
                  <Typography variant="body2" color="text.secondary">
                    取得日時: {formatDate(position.company.source_fetched_at)}
                  </Typography>
                )}
              </Stack>
            </Box>
          )}

          {/* 職務内容 */}
          {position.description && (
            <Box>
              <Typography variant="caption" fontWeight="bold" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                職務内容
              </Typography>
              <Typography variant="body2" sx={{ whiteSpace: 'pre-line' }}>
                {position.description.length > 300
                  ? position.description.slice(0, 300) + '…'
                  : position.description}
              </Typography>
            </Box>
          )}

          {/* 必須スキル */}
          {reqSkills.length > 0 && (
            <Box>
              <Typography variant="caption" fontWeight="bold" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                必須スキル
              </Typography>
              <Stack direction="row" flexWrap="wrap" gap={0.5}>
                {withStableKeys(reqSkills).map(({ key, item: s }) => (
                  <Chip key={key} label={s} size="small" color="primary" variant="outlined" />
                ))}
              </Stack>
            </Box>
          )}

          {/* 歓迎スキル */}
          {prefSkills.length > 0 && (
            <Box>
              <Typography variant="caption" fontWeight="bold" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                歓迎スキル
              </Typography>
              <Stack direction="row" flexWrap="wrap" gap={0.5}>
                {withStableKeys(prefSkills).map(({ key, item: s }) => (
                  <Chip key={key} label={s} size="small" variant="outlined" />
                ))}
              </Stack>
            </Box>
          )}
        </Stack>
      </Collapse>
    </AdminListCard>
  )
}

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  // 承認・却下は掲載状態を全テナントに対して変える操作なのでシステム管理者だけ
  const [isPlatform, setIsPlatform] = useState(false)
  const [jobPositions, setJobPositions] = useState<JobPosition[]>([])
  // 空の文言は 'ready' のときだけ出す（取得中・失敗で「求人がありません」と誤解させない）
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'error'>('loading')
  const [loadingMore, setLoadingMore] = useState(false)
  // 一覧APIは1回100件まで。件数比較では続きが分からないので、応答の has_more を使う
  const [hasMore, setHasMore] = useState(false)
  const [error, setError] = useState('')
  // 未公開企業の求人を承認する確認ダイアログで確認中の求人ID。null なら閉じている
  const [publishConfirmId, setPublishConfirmId] = useState<number | null>(null)
  const [filterStatus, setFilterStatus] = useState<'all' | 'draft' | 'published' | 'rejected'>('all')

  type PositionsPage = { positions: JobPosition[]; hasMore: boolean }

  /** offset 件目から1ページ取る。失敗は error に出し、取得済みの一覧は残す。 */
  const fetchPage = async (offset: number): Promise<PositionsPage | null> => {
    const fail = (message: string) => {
      setError(message)
      // 続きの失敗で error にすると、その後の絞り込み 0 件が空の文言にならない
      if (offset === 0) setLoadState('error')
    }
    try {
      const res = await fetch(
        `/api/admin/job-positions?limit=${POSITIONS_PAGE_SIZE}&offset=${offset}`,
        { headers: authService.getAdminFetchHeaders() },
      )
      const data: { positions?: JobPosition[]; has_more?: boolean; error?: string } | null =
        await res.json().catch(() => null)
      if (!res.ok || data === null) {
        fail(data?.error || '求人の取得に失敗しました')
        return null
      }
      return { positions: data.positions || [], hasMore: data.has_more === true }
    } catch {
      fail('求人の取得に失敗しました。通信状況を確かめて、もう一度お試しください')
      return null
    }
  }

  const applyPage = (positions: JobPosition[], more: boolean) => {
    setJobPositions(positions)
    setHasMore(more)
    setError('')
    setLoadState('ready')
  }

  const loadFirst = async () => {
    const page = await fetchPage(0)
    if (!page) return
    applyPage(page.positions, page.hasMore)
  }

  useEffect(() => {
    void loadFirst()
  }, [])

  useEffect(() => {
    getAdminSchoolAccess()
      .then((access) => setIsPlatform(!access.restricted))
      .catch(() => setIsPlatform(false))
  }, [])

  // 企業が未公開のときだけ、確認ダイアログで確定してから承認する
  const handlePublish = async (id: number) => {
    const position = jobPositions.find((p) => p.id === id)
    if (isCompanyUnpublished(position?.company)) {
      setPublishConfirmId(id)
      return
    }
    await publishPosition(id)
  }

  /** 求人の状態を PATCH し、失敗はエラーに出し、成功したら一覧を取得し直す。 */
  const changePositionStatus = async (id: number, action: 'publish' | 'reject', failure: string) => {
    // 通信が切れたときや、エラーの応答が JSON でないときも、黙って終わらずにエラーを出す（#2614 のレビュー）
    try {
      const res = await fetch(`/api/admin/job-positions/${id}/${action}`, {
        method: 'PATCH',
        headers: authService.getAdminFetchHeaders(),
      })
      if (!res.ok) {
        const data: { error?: string } | null = await res.json().catch(() => null)
        setError(data?.error || failure)
        return
      }
    } catch {
      setError(`${failure}。通信状況を確かめて、もう一度お試しください`)
      return
    }
    await reloadVisible(jobPositions.length)
  }
  const publishPosition = (id: number) => changePositionStatus(id, 'publish', '承認に失敗しました')
  const handleReject = (id: number) => changePositionStatus(id, 'reject', '却下に失敗しました')

  /** いま見えている件数まで、100件ずつ取り直す。失敗したページで止め、取得済みは残す。 */
  const reloadVisible = async (loaded: number) => {
    const want = Math.max(loaded, POSITIONS_PAGE_SIZE)
    const all: JobPosition[] = []
    let offset = 0
    let more = false
    for (;;) {
      const page = await fetchPage(offset)
      if (!page) return
      all.push(...page.positions)
      more = page.hasMore
      offset += page.positions.length
      if (!more || page.positions.length === 0 || offset >= want) break
    }
    applyPage(all, more)
  }

  const loadMore = async () => {
    if (loadingMore) return
    setLoadingMore(true)
    const page = await fetchPage(jobPositions.length)
    if (page) {
      setJobPositions((prev) => [...prev, ...page.positions])
      setHasMore(page.hasMore)
      setError('')
      setLoadState('ready')
    }
    setLoadingMore(false)
  }

  const filtered = jobPositions.filter((p) => {
    if (filterStatus === 'all') return true
    return (p.data_status || 'draft') === filterStatus
  })
  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title="求人管理"
        description="クローリングで取得した求人情報を審査・公開します。各求人の▼ボタンでクロール元URL・スキル・職務内容を確認できます。"
        backHref="/admin"
        actions={
          <>
            <Button variant="outlined" size="small" component={Link} href="/admin/companies">
              企業管理
            </Button>
            <Button variant="outlined" size="small" component={Link} href="/admin/graduate-employments">
              就職情報管理
            </Button>
          </>
        }
      />

      {!(loadState === 'error' && jobPositions.length === 0) && <ErrorAlert error={error} />}

      <AdminPanel
        title={`求人一覧 (${filtered.length}件${hasMore ? '・一部のみ表示' : ''})`}
        headerRight={
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            {(['all', 'draft', 'published', 'rejected'] as const).map((s) => (
              <Chip
                key={s}
                label={s === 'all' ? 'すべて' : s === 'draft' ? '審査中' : s === 'published' ? '公開' : '却下'}
                variant={filterStatus === s ? 'filled' : 'outlined'}
                color={s === 'published' ? 'success' : s === 'rejected' ? 'error' : s === 'draft' ? 'warning' : 'default'}
                onClick={() => setFilterStatus(s)}
                clickable
              />
            ))}
          </Stack>
        }
      >
        <AdminPanelBody>
          {hasMore && (
            <Alert
              severity="info"
              sx={{ mb: 2 }}
              action={
                <Button color="inherit" size="small" disabled={loadingMore} onClick={() => void loadMore()}>
                  さらに読み込む
                </Button>
              }
            >
              新しい順に {jobPositions.length} 件だけ表示しています。
            </Alert>
          )}
          <Stack spacing={1}>
            {loadState === 'loading' ? (
              <ListSkeleton rows={3} label="求人を読み込み中" />
            ) : loadState === 'error' && jobPositions.length === 0 ? (
              <ErrorState
                title={error || '求人の取得に失敗しました'}
                description="通信状態を確認して、もう一度お試しください。"
                onRetry={() => { void loadFirst() }}
              />
            ) : filtered.length === 0 ? (
              <Typography variant="body2" color="text.secondary">
                該当する求人がありません。
              </Typography>
            ) : (
              filtered.map((position) => (
                <JobPositionCard
                  key={position.id}
                  position={position}
                  isPlatform={isPlatform}
                  onPublish={handlePublish}
                  onReject={handleReject}
                />
              ))
            )}
          </Stack>
        </AdminPanelBody>
      </AdminPanel>

      <ConfirmDialog
        open={publishConfirmId !== null}
        title="未公開企業の求人を承認"
        message="この企業はまだ公開されていません。求人だけ承認しても学生には表示されません。続行しますか？"
        confirmLabel="承認する"
        onConfirm={async () => {
          if (publishConfirmId === null) return
          try {
            await publishPosition(publishConfirmId)
          } finally {
            setPublishConfirmId(null)
          }
        }}
        onCancel={() => setPublishConfirmId(null)}
      />
    </PageContainer>
  )
}
