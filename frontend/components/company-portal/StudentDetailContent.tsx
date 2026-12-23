'use client'

import { FormEvent, useEffect, useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Divider,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { visuallyHidden } from '@mui/utils'
import { PageContainer } from '@/components/admin/PageContainer'
import { companyAuthService } from '@/lib/company/auth'
import { SharedResumeDialog } from '@/components/resume-sharing/SharedResumeDialog'
import { companyStudentService, StudentDetail, StudentTag } from '@/lib/company/students'
import { FetchTimeoutError } from '@/lib/fetch-timeout'
import { UserFacingApiError } from '@/lib/user-facing-error'
import { SendScoutDialog } from '@/components/company-portal/SendScoutDialog'
import { PageLoading } from '@/components/common/PageLoading'

type TagMutation = 'adding' | 'removing'

/** スカウト公開に同意した学生の表示名。未設定のときはIDの仮名にしない。 */
export function displayStudentName(name: string | undefined): string {
  const trimmed = name?.trim() ?? ''
  return trimmed || '氏名非公開'
}

/** 面接レポートのJSON文字列配列を安全にパースする（不正なJSONは無視する） */
function parseJsonList(raw: string): string[] {
  if (!raw) return []
  try {
    const parsed: unknown = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : []
  } catch {
    return []
  }
}

export function StudentDetailContent({ userId }: { userId: number }) {
  const [resumeOpen, setResumeOpen] = useState(false)
  const router = useRouter()
  const [detail, setDetail] = useState<StudentDetail | null>(null)
  const [tags, setTags] = useState<StudentTag[]>([])
  const [newTag, setNewTag] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [tagError, setTagError] = useState('')
  const [tagMutation, setTagMutation] = useState<TagMutation | null>(null)
  const tagMutationPending = useRef(false)
  const tagInputRef = useRef<HTMLInputElement>(null)
  const restoreTagInputFocus = useRef(false)
  const [scoutOpen, setScoutOpen] = useState(false)

  useEffect(() => {
    if (!companyAuthService.getStoredUser()) {
      router.replace('/company-portal/sign-in')
      return
    }

    let active = true
    companyStudentService
      .detail(userId)
      .then((data) => {
        if (!active) return
        setDetail(data)
        setTags(data.tags || [])
      })
      .catch((error) => {
        if (active) setError(error instanceof Error ? error.message : '学生情報の取得に失敗しました')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [router, userId])

  useEffect(() => {
    if (tagMutation !== null || !restoreTagInputFocus.current) return
    restoreTagInputFocus.current = false
    // 入力欄が再び有効になってから、操作中にほかの要素へ移っていない場合だけ戻す。
    if (document.activeElement === document.body) tagInputRef.current?.focus()
  }, [tagMutation])

  const updateTags = async (mutation: TagMutation, update: () => Promise<void>) => {
    // 再描画前の連続操作を止め、追加と削除の応答が互いの結果を上書きするのを防ぐ。
    if (tagMutationPending.current) return
    tagMutationPending.current = true
    setTagMutation(mutation)
    setTagError('')
    try {
      await update()
    } catch (error) {
      const fallback = mutation === 'adding' ? 'タグの追加に失敗しました' : 'タグの削除に失敗しました'
      setTagError(error instanceof UserFacingApiError || error instanceof FetchTimeoutError ? error.message : fallback)
    } finally {
      tagMutationPending.current = false
      setTagMutation(null)
    }
  }

  const addTag = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const name = newTag.trim()
    if (!name) return
    void updateTags('adding', async () => {
      restoreTagInputFocus.current = document.activeElement === tagInputRef.current
      const res = await companyStudentService.addTag(userId, name)
      setTags(res.tags)
      setNewTag('')
    })
  }

  const removeTag = (tagId: number) => {
    void updateTags('removing', async () => {
      await companyStudentService.removeTag(userId, tagId)
      setTags((prev) => prev.filter((t) => t.id !== tagId))
    })
  }

  if (loading) {
    return (
      <PageContainer maxWidth={880}>
        <PageLoading message="学生の詳細を読み込み中" fullScreen={false} />
      </PageContainer>
    )
  }

  if (error || !detail) {
    return (
      <PageContainer maxWidth={880}>
        <Alert severity="error">{error || '学生情報を表示できません'}</Alert>
        <Button sx={{ mt: 2 }} onClick={() => router.push('/company-portal/students')}>
          一覧へ戻る
        </Button>
      </PageContainer>
    )
  }

  const summary = detail.analysis.chat_summary
  const studentName = displayStudentName(detail.analysis.name)

  return (
    <PageContainer maxWidth={880}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'stretch', sm: 'center' }}
        spacing={1}
        sx={{ mb: 2 }}
      >
        <Button onClick={() => router.push('/company-portal/students')}>← 一覧へ戻る</Button>
        <Button variant="contained" onClick={() => setScoutOpen(true)}>
          スカウトする
        </Button>
      </Stack>

      <Typography variant="h4" component="h1" fontWeight="bold">
        {studentName}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        学生プロフィール
      </Typography>
      {detail.scout_accepted && (
        <Button variant="outlined" sx={{ mb: 2 }} onClick={() => setResumeOpen(true)}>共有された履歴書を見る</Button>
      )}
      {resumeOpen && <SharedResumeDialog key={userId} scope="students" id={userId} onClose={() => setResumeOpen(false)} />}

      <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '10px', mb: 3 }}>
        <CardContent>
          <Typography variant="h6" component="h2" gutterBottom>
            自社タグ
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
            タグは自社内でのみ表示され、他社からは見えません。
          </Typography>
          <Box component="span" role="status" sx={visuallyHidden}>
            {tagMutation === 'adding' && 'タグを追加中'}
            {tagMutation === 'removing' && 'タグを削除中'}
          </Box>
          {tagError && (
            <Alert severity="error" sx={{ mb: 1 }}>
              {tagError}
            </Alert>
          )}
          <Stack direction="row" spacing={1} sx={{ mb: 2, flexWrap: 'wrap', gap: 1 }}>
            {tags.length === 0 ? (
              <Typography variant="body2" color="text.secondary">
                タグはまだありません
              </Typography>
            ) : (
              tags.map((t) => (
                <Chip
                  key={t.id}
                  label={t.tag_name}
                  onDelete={() => removeTag(t.id)}
                  disabled={tagMutation !== null}
                  aria-disabled={tagMutation !== null || undefined}
                  skipFocusWhenDisabled
                />
              ))
            )}
          </Stack>
          <Stack component="form" onSubmit={addTag} direction="row" spacing={1}>
            <TextField
              size="small"
              label="タグを追加"
              placeholder="例: 即戦力"
              value={newTag}
              inputRef={tagInputRef}
              onChange={(e) => setNewTag(e.target.value)}
              inputProps={{ maxLength: 64 }}
              disabled={tagMutation !== null}
              sx={{ minWidth: 0 }}
            />
            <Button
              type="submit"
              variant="outlined"
              disabled={tagMutation !== null || !newTag.trim()}
              sx={{ minWidth: 88, flexShrink: 0 }}
            >
              {tagMutation === 'adding' ? '追加中…' : '追加'}
            </Button>
          </Stack>
        </CardContent>
      </Card>

      {summary && (
        <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '10px', mb: 3 }}>
          <CardContent>
            <Typography variant="h6" component="h2" gutterBottom>
              AI分析サマリー
            </Typography>
            {/* SOCAIAGENT-1011: AI の要約を確定した評価として受け取らせない（UI ルール 6 章）。AI の出力そのものは変えない */}
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 1.5 }}>
              AIが面接・診断の記録から整理した参考情報です。適性を断定するものではありません。
            </Typography>
            {summary.strengths && (
              <>
                <Typography variant="subtitle2">強み</Typography>
                <Typography variant="body2" sx={{ mb: 1 }}>
                  {summary.strengths}
                </Typography>
              </>
            )}
            {summary.weaknesses && (
              <>
                <Typography variant="subtitle2">課題</Typography>
                <Typography variant="body2" sx={{ mb: 1 }}>
                  {summary.weaknesses}
                </Typography>
              </>
            )}
            {summary.recommended_working_style && (
              <>
                <Typography variant="subtitle2">向いている働き方</Typography>
                <Typography variant="body2">{summary.recommended_working_style}</Typography>
              </>
            )}
          </CardContent>
        </Card>
      )}

      <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '10px' }}>
        <CardContent>
          <Typography variant="h6" component="h2" gutterBottom>
            面接実績
          </Typography>
          {detail.analysis.interview_reports.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              面接レポートはまだありません
            </Typography>
          ) : (
            detail.analysis.interview_reports.map((report, index) => (
              <Box key={report.session_id}>
                {index > 0 && <Divider sx={{ my: 2 }} />}
                <Typography variant="body2" sx={{ mb: 1 }}>
                  {report.summary_text}
                </Typography>
                {parseJsonList(report.strengths_json).length > 0 && (
                  <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap', gap: 1 }}>
                    {parseJsonList(report.strengths_json).map((s) => (
                      <Chip key={s} label={s} size="small" color="primary" variant="outlined" />
                    ))}
                  </Stack>
                )}
              </Box>
            ))
          )}
        </CardContent>
      </Card>

      <SendScoutDialog
        open={scoutOpen}
        userId={userId}
        studentName={studentName}
        onClose={() => setScoutOpen(false)}
      />
    </PageContainer>
  )
}
