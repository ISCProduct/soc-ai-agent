'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { UserFacingApiError } from '@/lib/user-facing-error'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import {
  Badge,
  Box,
  Button,
  Card,
  CardActionArea,
  CardContent,
  Container,
  Dialog,
  DialogContent,
  DialogTitle,
  IconButton,
  Skeleton,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import { Alert } from '@/components/common/Alert'
import {
  MAX_CONSULTATION_LENGTH,
  askTeacher,
  countConsultationChars,
  fetchStudentConsultations,
  fetchStudentThread,
  fetchStudentUnread,
  replyAsStudent,
  type StudentConsultationItem,
} from '@/lib/consultation'
import { ConsultationThread } from '@/components/consultation/ConsultationThread'

/**
 * 先生への相談（#2028）。先生からの案内に返信したり、自分から質問したりできる。
 * 担当校の先生だけが読める。一覧は相談専用の API から取り、閉じた案内や古い相談も「さらに読み込む」で辿れる。
 */
export default function ConsultationsPage() {
  const router = useRouter()
  const [threads, setThreads] = useState<StudentConsultationItem[]>([])
  const [nextCursor, setNextCursor] = useState('')
  const [unread, setUnread] = useState<Record<string, number>>({})
  const [unreadError, setUnreadError] = useState(false)
  const [loading, setLoading] = useState(true)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState('')
  const [moreError, setMoreError] = useState(false)
  const [openId, setOpenId] = useState<number | null>(null)
  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  const [askError, setAskError] = useState('')

  // 未読の取得は、スレッドを開いたあとなどに並行して走る。最後に始めた取得の結果だけを使う
  const unreadSeq = useRef(0)
  const refreshUnread = useCallback(async () => {
    const seq = ++unreadSeq.current
    try {
      const u = await fetchStudentUnread()
      if (seq !== unreadSeq.current) return
      setUnread(u.by_guidance)
      setUnreadError(false)
    } catch {
      // 未読の印は補助なので一覧は出したまま、取れなかったことだけ知らせる
      if (seq === unreadSeq.current) setUnreadError(true)
    }
  }, [])

  const listSeq = useRef(0)
  const load = useCallback(async () => {
    const seq = ++listSeq.current
    setLoading(true)
    setError('')
    setMoreError(false)
    try {
      const page = await fetchStudentConsultations()
      if (seq !== listSeq.current) return
      setThreads(page.items)
      setNextCursor(page.next_cursor)
      setUnread(Object.fromEntries(page.items.map((t) => [String(t.guidance_id), t.unread])))
      setUnreadError(false)
    } catch {
      if (seq === listSeq.current) setError('相談を読み込めませんでした。通信状況を確認して、もう一度お試しください')
    } finally {
      if (seq === listSeq.current) setLoading(false)
    }
  }, [])

  const loadMore = async () => {
    if (!nextCursor || loading || loadingMore) return
    const seq = listSeq.current
    setLoadingMore(true)
    setMoreError(false)
    try {
      const page = await fetchStudentConsultations(nextCursor)
      if (seq !== listSeq.current) return
      setThreads((prev) => [...prev, ...page.items.filter((t) => !prev.some((p) => p.guidance_id === t.guidance_id))])
      setNextCursor(page.next_cursor)
      setUnread((prev) => ({ ...prev, ...Object.fromEntries(page.items.map((t) => [String(t.guidance_id), t.unread])) }))
    } catch {
      if (seq === listSeq.current) setMoreError(true)
    } finally {
      setLoadingMore(false)
    }
  }

  useEffect(() => {
    void load()
    // ホームの案内の「返信する」から ?thread=ID で開く
    const id = Number(new URLSearchParams(window.location.search).get('thread'))
    if (Number.isSafeInteger(id) && id > 0) setOpenId(id)
  }, [load])

  // ホームの「返信する」から ?thread=ID で開いた場合、閉じても URL に残ると再読み込みで開き直す。
  // 履歴は増やさず、thread があるときだけ消す（質問を送って開いた場合は URL に無い）。
  const closeThread = () => {
    setOpenId(null)
    if (new URLSearchParams(window.location.search).has('thread')) {
      router.replace('/consultations', { scroll: false })
    }
  }

  const ask = async () => {
    const body = question.trim()
    if (!body) return
    setAsking(true)
    setAskError('')
    try {
      const thread = await askTeacher(body)
      // 送信中は入力欄を止めているので、ここで消すのは送った文章だけ
      setQuestion('')
      void load()
      setOpenId(thread.guidance_id)
    } catch (e) {
      setAskError(e instanceof UserFacingApiError ? e.message : '質問を送れませんでした')
    } finally {
      setAsking(false)
    }
  }

  const loadOpen = useCallback(() => fetchStudentThread(openId ?? 0), [openId])
  const sendOpen = useCallback((body: string) => replyAsStudent(openId ?? 0, body), [openId])
  const length = countConsultationChars(question)
  const tooLong = length > MAX_CONSULTATION_LENGTH

  return (
    <Box sx={{ minHeight: 'var(--student-content-height, 100dvh)', bgcolor: 'background.default' }}>
      <Container maxWidth="md" sx={{ py: 3, pb: { xs: 12, md: 4 } }}>
        <Typography variant="h5" component="h1" fontWeight="bold" gutterBottom>先生への相談</Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          進路や就職活動のことを、学校の先生に相談できます。内容はあなたの学校の先生だけが読めます。
        </Typography>

        <Card variant="outlined" sx={{ mb: 3 }}>
          <CardContent>
            <Typography variant="subtitle1" component="h2" fontWeight="bold" gutterBottom>先生に質問する</Typography>
            <TextField
              label="質問の内容"
              multiline
              minRows={3}
              fullWidth
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
              disabled={asking}
              error={tooLong}
              helperText={tooLong ? `${MAX_CONSULTATION_LENGTH}文字以内にしてください（${length}文字）` : `${length} / ${MAX_CONSULTATION_LENGTH}`}
            />
            {askError && <ErrorAlert error={askError} sx={{ mt: 1 }} onClose={() => setAskError('')} />}
            <Box sx={{ textAlign: 'right', mt: 1 }}>
              <Button variant="contained" onClick={() => void ask()} disabled={asking || !question.trim() || tooLong}>
                {asking ? '送信中…' : '質問を送る'}
              </Button>
            </Box>
          </CardContent>
        </Card>

        <Typography variant="subtitle1" component="h2" fontWeight="bold" gutterBottom>やり取り</Typography>
        {moreError && (
          <ErrorState title="相談の続きを読み込めませんでした" onRetry={() => void loadMore()} />
        )}
        {error && (
          <ErrorState title={error} onRetry={() => void load()} />
        )}
        {unreadError && (
          <Alert severity="warning" role="alert" sx={{ mb: 1 }} action={<Button color="inherit" size="small" onClick={() => void refreshUnread()}>再取得</Button>}>
            未読の数を読み込めませんでした。
          </Alert>
        )}
        {loading && threads.length === 0 && (
          <Stack spacing={1} aria-label="相談を読み込み中">
            {[0, 1].map((i) => <Skeleton key={i} variant="rounded" height={64} />)}
          </Stack>
        )}
        {!loading && !error && threads.length === 0 && (
          <Typography color="text.secondary">まだやり取りはありません。先生からの案内や、あなたの質問がここに表示されます。</Typography>
        )}
        <Stack component="ul" spacing={1} sx={{ listStyle: 'none', p: 0, m: 0 }}>
          {threads.map((t) => {
            const n = unread[String(t.guidance_id)] ?? 0
            return (
              <Box component="li" key={t.guidance_id}>
                <Card variant="outlined">
                  <CardActionArea onClick={() => setOpenId(t.guidance_id)} aria-label={`${t.kind === 'question' ? 'あなたの質問' : '先生からの案内'}を開く${n > 0 ? `（未読 ${n} 件）` : ''}`}>
                    <CardContent sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
                      <Badge color="error" badgeContent={n} invisible={n === 0}>
                        <Typography variant="caption" color="primary" sx={{ minWidth: 72 }}>
                          {t.kind === 'question' ? 'あなたの質問' : '先生から'}
                        </Typography>
                      </Badge>
                      <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{t.message}</Typography>
                    </CardContent>
                  </CardActionArea>
                </Card>
              </Box>
            )
          })}
        </Stack>
        {nextCursor && (
          <Box sx={{ textAlign: 'center', mt: 2 }}>
            <Button onClick={() => void loadMore()} disabled={loading || loadingMore}>{loadingMore ? '読み込み中…' : 'さらに読み込む'}</Button>
          </Box>
        )}
      </Container>

      <Dialog open={openId !== null} onClose={closeThread} fullWidth maxWidth="sm" aria-labelledby="student-consultation-dialog-title">
        <DialogTitle id="student-consultation-dialog-title" sx={{ pr: 6 }}>
          相談のやり取り
          <IconButton aria-label="閉じる" onClick={closeThread} sx={{ position: 'absolute', right: 8, top: 8 }}>
            <CloseIcon />
          </IconButton>
        </DialogTitle>
        <DialogContent dividers>
          {openId !== null && <ConsultationThread key={openId} me="student" load={loadOpen} send={sendOpen} onChanged={() => void refreshUnread()} />}
        </DialogContent>
      </Dialog>
    </Box>
  )
}
