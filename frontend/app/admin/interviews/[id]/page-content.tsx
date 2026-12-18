'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { useEffect, useRef, useState } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { useParams } from 'next/navigation'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import { UserFacingApiError } from '@/lib/user-facing-error'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'

type InterviewVideo = {
  id: number
  session_id: number
  user_id: number
  drive_file_id: string
  drive_file_url: string
  file_name: string
  file_size_bytes: number
  mime_type: string
  status: string
  error_message?: string
  uploaded_at?: string
  created_at: string
}

const VIDEO_STATUS: Record<string, { label: string; color: 'default' | 'primary' | 'warning' | 'success' | 'error' }> = {
  pending: { label: '待機中', color: 'default' },
  uploading: { label: 'アップロード中', color: 'primary' },
  done: { label: '完了', color: 'success' },
  error: { label: 'エラー', color: 'error' },
}

// Backend の英語の文言（"school access denied" など）を画面に出さないよう、ステータスで日本語にする。
function videoErrorMessage(e: unknown): string {
  if (!(e instanceof UserFacingApiError)) return toAdminErrorMessage(e)
  if (e.status === 403) return 'この学校の録画を見る権限がありません。'
  if (e.status === 404) return '録画が見つかりませんでした。'
  if (e.status === 422) return '録画の準備がまだできていません。しばらくしてから再度お試しください。'
  if (e.status >= 500) return '録画の URL を取得できませんでした。時間をおいて再度お試しください。'
  return toAdminErrorMessage(e)
}

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const params = useParams()
  const sessionId = params.id as string

  const [videos, setVideos] = useState<InterviewVideo[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [playingURL, setPlayingURL] = useState<string | null>(null)
  const [urlLoading, setUrlLoading] = useState<{ id: number; kind: 'play' | 'download' } | null>(null)
  const [urlError, setUrlError] = useState('')
  // URL 取得の連番。最新以外の応答は捨て、後着で別の生徒の録画に入れ替わらないようにする。
  const urlRequestSeq = useRef(0)

  useEffect(() => {
    const fetchVideos = async () => {
      setLoading(true)
      setError('')
      try {
        const data = await adminFetchJson<{ videos?: InterviewVideo[] }>(
          `/api/admin/interviews/${sessionId}/videos`,
          { headers: authService.getAdminFetchHeaders() },
          '動画一覧の取得に失敗しました',
        )
        setVideos(data?.videos || [])
      } catch (e) {
        setError(
          e instanceof UserFacingApiError && e.status >= 500
            ? '録画の一覧を取得できませんでした。時間をおいて再度お試しください。'
            : videoErrorMessage(e),
        )
      } finally {
        setLoading(false)
      }
    }
    fetchVideos()
  }, [sessionId])

  // 再生も DL も署名付き URL を Backend から都度もらう（S3 の生 URL は非公開で 403 になる）。
  const fetchVideoURL = async (video: InterviewVideo, download: boolean): Promise<string | null> => {
    if (video.status !== 'done') return null
    const seq = ++urlRequestSeq.current
    const isLatest = () => seq === urlRequestSeq.current
    setUrlLoading({ id: video.id, kind: download ? 'download' : 'play' })
    setUrlError('')
    try {
      const data = await adminFetchJson<{ url?: string }>(
        `/api/admin/interviews/${sessionId}/videos/${video.id}/url${download ? '?download=1' : ''}`,
        { headers: authService.getAdminFetchHeaders() },
        download ? 'ダウンロード用URLの取得に失敗しました' : '再生用URLの取得に失敗しました',
      )
      if (!isLatest()) return null
      if (!data?.url) {
        setUrlError('動画のURLを取得できませんでした。時間をおいて再度お試しください。')
        return null
      }
      return data.url
    } catch (e) {
      if (!isLatest()) return null
      // 503 は共通処理だと「接続できません」になるが、DL の 503 は S3 未設定で待っても直らない。
      setUrlError(
        download && e instanceof UserFacingApiError && e.status === 503
          ? '録画の保存先が設定されていないため、ダウンロードできません'
          : videoErrorMessage(e),
      )
      return null
    } finally {
      if (isLatest()) setUrlLoading(null)
    }
  }

  const handlePlayVideo = async (video: InterviewVideo) => {
    setPlayingURL(null)
    const url = await fetchVideoURL(video, false)
    if (url) setPlayingURL(url)
  }

  const handleDownloadVideo = async (video: InterviewVideo) => {
    const url = await fetchVideoURL(video, true)
    if (!url) return
    // attachment 付きの署名付き URL を一時的な <a download> で開く。画面は遷移せずに保存される。
    const a = document.createElement('a')
    a.href = url
    a.download = video.file_name
    document.body.appendChild(a)
    a.click()
    a.remove()
  }

  const formatBytes = (bytes: number) => {
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
    return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title={`面接セッション #${sessionId} — 動画一覧`}
        backHref="/admin/interviews"
      />

      {error && (
        <Alert severity="error" sx={{ mb: 2 }}>
          {error}
        </Alert>
      )}
      {urlError && (
        <Alert severity="error" sx={{ mb: 2 }}>
          {urlError}
        </Alert>
      )}

      {playingURL && (
        <Card elevation={0} sx={{ mb: 3, border: '1px solid', borderColor: 'primary.main', borderRadius: 1 }}>
          <CardContent>
            <Typography variant="h6" gutterBottom>
              動画プレイヤー
            </Typography>
            <Box
              component="video"
              src={playingURL}
              controls
              onError={() => setUrlError('再生用の URL の有効期限が切れたか、読み込めませんでした。もう一度「再生」を押してください')}
              sx={{ width: '100%', maxHeight: 480, borderRadius: 1, bgcolor: 'black' }}
            />
            <Button
              size="small"
              variant="text"
              sx={{ mt: 1 }}
              onClick={() => setPlayingURL(null)}
            >
              閉じる
            </Button>
          </CardContent>
        </Card>
      )}

      <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        <CardContent>
          <Typography variant="h6" gutterBottom>
            録画動画
          </Typography>
          <Divider sx={{ mb: 2 }} />
          {!loading && videos.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              このセッションに動画はありません。
            </Typography>
          ) : (
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>ID</TableCell>
                    <TableCell>ファイル名</TableCell>
                    <TableCell>サイズ</TableCell>
                    <TableCell>ステータス</TableCell>
                    <TableCell>アップロード日時</TableCell>
                    <TableCell align="right">操作</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {loading ? (
                    <TableSkeletonRows rows={3} columns={6} rowHeight={48} label="録画の一覧を読み込み中" />
                  ) : videos.map((video) => {
                    const st = VIDEO_STATUS[video.status] ?? { label: video.status, color: 'default' as const }
                    return (
                      <TableRow key={video.id}>
                        <TableCell>{video.id}</TableCell>
                        <TableCell>
                          <Typography variant="body2" sx={{ wordBreak: 'break-all' }}>
                            {video.file_name}
                          </Typography>
                          <Typography variant="caption" color="text.secondary">
                            {video.mime_type}
                          </Typography>
                        </TableCell>
                        <TableCell>{formatBytes(video.file_size_bytes)}</TableCell>
                        <TableCell>
                          <Chip label={st.label} color={st.color} size="small" />
                          {video.error_message && (
                            <Typography variant="caption" color="error" display="block">
                              {video.error_message}
                            </Typography>
                          )}
                        </TableCell>
                        <TableCell>
                          {video.uploaded_at
                            ? formatDateTime(video.uploaded_at)
                            : '—'}
                        </TableCell>
                        <TableCell align="right">
                          <Stack direction="row" spacing={1} justifyContent="flex-end">
                            <Button
                              size="small"
                              variant="contained"
                              disabled={video.status !== 'done' || urlLoading !== null}
                              onClick={() => handlePlayVideo(video)}
                            >
                              {urlLoading?.id === video.id && urlLoading.kind === 'play' ? (
                                <CircularProgress size={16} />
                              ) : (
                                '再生'
                              )}
                            </Button>
                            {video.status === 'done' && (
                              <Button
                                size="small"
                                variant="outlined"
                                disabled={urlLoading !== null}
                                onClick={() => handleDownloadVideo(video)}
                              >
                                {urlLoading?.id === video.id && urlLoading.kind === 'download' ? (
                                  <CircularProgress size={16} />
                                ) : (
                                  'DL'
                                )}
                              </Button>
                            )}
                          </Stack>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </CardContent>
      </Card>
    </PageContainer>
  )
}
