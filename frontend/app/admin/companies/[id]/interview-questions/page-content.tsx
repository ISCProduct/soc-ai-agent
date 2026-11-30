'use client'

import { useEffect, useState } from 'react'
import { useParams } from 'next/navigation'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  MenuItem,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome'
import DeleteIcon from '@mui/icons-material/Delete'
import EditIcon from '@mui/icons-material/Edit'
import { authService } from '@/lib/auth'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { AdminFormContainer } from '@/components/admin/AdminFormContainer'
import { ErrorAlert } from '@/components/common/ErrorAlert'

const CATEGORIES = ['志望動機', '職務経験', '技術', 'カルチャーフィット', '強み・弱み', 'キャリアビジョン', 'その他']

type Question = {
  id: number
  company_id: number
  position: string
  category: string
  question_text: string
  evaluation_intent: string | null
  priority: number
  is_required: boolean
  created_at: string
  updated_at: string
}

type QuestionForm = {
  position: string
  category: string
  question_text: string
  evaluation_intent: string
  priority: number
  is_required: boolean
}

type GeneratedQuestion = {
  category: string
  position: string
  question_text: string
  evaluation_intent?: string
  priority: number
  is_required: boolean
}

const EMPTY_FORM: QuestionForm = {
  position: '',
  category: '志望動機',
  question_text: '',
  evaluation_intent: '',
  priority: 0,
  is_required: false,
}

export default function PageContent() {
  const params = useParams()
  const id = params.id as string

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user?.is_admin && !user?.is_staff) window.location.href = '/'
  }, [])

  // 企業マスタ・面接質問は全校共有のため、書き込みはシステム管理者のみ（API も 403 を返す）
  const [isPlatform, setIsPlatform] = useState(false)
  useEffect(() => {
    getAdminSchoolAccess()
      .then((access) => setIsPlatform(!access.restricted))
      .catch(() => setIsPlatform(false))
  }, [])

  const [companyName, setCompanyName] = useState('')
  const [questions, setQuestions] = useState<Question[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')

  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [form, setForm] = useState<QuestionForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [deleteConfirmId, setDeleteConfirmId] = useState<number | null>(null)

  const [generating, setGenerating] = useState(false)
  const [generateDialogOpen, setGenerateDialogOpen] = useState(false)
  const [generatedQuestions, setGeneratedQuestions] = useState<GeneratedQuestion[]>([])
  const [selectedIndices, setSelectedIndices] = useState<Set<number>>(new Set())
  const [addingGenerated, setAddingGenerated] = useState(false)

  const fetchJSON = async (url: string) => {
    const response = await fetch(url, { headers: authService.getAdminFetchHeaders() })
    if (!response.ok) {
      throw new Error(`Request failed: ${response.status}`)
    }
    return response.json()
  }

  const fetchQuestions = () => {
    setLoading(true)
    setError('')
    Promise.all([
      fetchJSON(`/api/admin/companies/${id}`),
      fetchJSON(`/api/admin/companies/${id}/interview-questions`),
    ])
      .then(([company, data]) => {
        setCompanyName(company.name || '')
        setQuestions(Array.isArray(data.questions) ? data.questions : [])
      })
      .catch(() => setError('データの取得に失敗しました'))
      .finally(() => setLoading(false))
  }

  useEffect(() => { fetchQuestions() }, [id])

  const openCreate = () => {
    setEditingId(null)
    setForm(EMPTY_FORM)
    setDialogOpen(true)
  }

  const openEdit = (q: Question) => {
    setEditingId(q.id)
    setForm({
      position: q.position,
      category: q.category,
      question_text: q.question_text,
      evaluation_intent: q.evaluation_intent ?? '',
      priority: q.priority,
      is_required: q.is_required,
    })
    setDialogOpen(true)
  }

  const handleSave = async () => {
    if (!form.category || !form.question_text.trim()) return
    setSaving(true)
    setError('')
    try {
      const url = editingId
        ? `/api/admin/companies/${id}/interview-questions/${editingId}`
        : `/api/admin/companies/${id}/interview-questions`
      const res = await fetch(url, {
        method: editingId ? 'PUT' : 'POST',
        headers: { 'Content-Type': 'application/json', ...authService.getAdminFetchHeaders() },
        body: JSON.stringify(form),
      })
      if (!res.ok) {
        const d = await res.json().catch(() => ({}))
        throw new Error(d?.message || d?.error || '保存に失敗しました')
      }
      setSuccess(editingId ? '質問を更新しました' : '質問を追加しました')
      setDialogOpen(false)
      fetchQuestions()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  const handleGenerate = async () => {
    setGenerating(true)
    setError('')
    try {
      const res = await fetch(`/api/admin/companies/${id}/interview-questions/generate`, {
        method: 'POST',
        headers: authService.getAdminFetchHeaders(),
      })
      const data = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(data?.message || data?.error || `AI生成に失敗しました (${res.status})`)
      const qs: GeneratedQuestion[] = data.questions ?? []
      setGeneratedQuestions(qs)
      setSelectedIndices(new Set(qs.map((_, i) => i)))
      setGenerateDialogOpen(true)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setGenerating(false)
    }
  }

  const toggleSelectIndex = (i: number) => {
    setSelectedIndices((prev) => {
      const next = new Set(prev)
      next.has(i) ? next.delete(i) : next.add(i)
      return next
    })
  }

  const handleAddGenerated = async () => {
    setAddingGenerated(true)
    setError('')
    const toAdd = generatedQuestions.filter((_, i) => selectedIndices.has(i))
    try {
      await Promise.all(
        toAdd.map((q) =>
          fetch(`/api/admin/companies/${id}/interview-questions`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', ...authService.getAdminFetchHeaders() },
            body: JSON.stringify(q),
          }),
        ),
      )
      setSuccess(`${toAdd.length}件の質問を追加しました`)
      setGenerateDialogOpen(false)
      fetchQuestions()
    } catch {
      setError('質問の追加に失敗しました')
    } finally {
      setAddingGenerated(false)
    }
  }

  const handleDelete = async (qid: number) => {
    setError('')
    try {
      const res = await fetch(`/api/admin/companies/${id}/interview-questions/${qid}`, {
        method: 'DELETE',
        headers: authService.getAdminFetchHeaders(),
      })
      if (!res.ok) throw new Error('削除に失敗しました')
      setSuccess('質問を削除しました')
      setDeleteConfirmId(null)
      fetchQuestions()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <AdminFormContainer
      title={`面接質問管理: ${companyName}`}
      maxWidth={960}
      backHref="/admin/companies"
      backLabel="企業一覧に戻る"
    >
      <ErrorAlert error={error} />
      {success && (
        <Alert severity="success" sx={{ mb: 2 }} onClose={() => setSuccess('')}>
          {success}
        </Alert>
      )}

      <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', mb: 2 }}>
        <Typography variant="body2" color="text.secondary">
          登録した質問はAI面接のシステムプロンプトに自動的に注入されます。
        </Typography>
        {isPlatform && (
          <Stack direction="row" spacing={1}>
            <Button
              variant="outlined"
              startIcon={generating ? <CircularProgress size={16} /> : <AutoAwesomeIcon />}
              onClick={handleGenerate}
              disabled={generating}
            >
              {generating ? 'AI生成中...' : 'AIで自動生成'}
            </Button>
            <Button variant="contained" startIcon={<AddIcon />} onClick={openCreate}>
              質問を追加
            </Button>
          </Stack>
        )}
      </Box>
      {!isPlatform && (
        <Alert severity="info" sx={{ mb: 2 }}>
          面接質問は全校で共有するため、追加・編集・削除はシステム管理者のみ行えます。修正が必要なときはシステム管理者に依頼してください。
        </Alert>
      )}

      {loading ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : questions.length === 0 ? (
        <Paper elevation={0} sx={{ p: 4, textAlign: 'center', border: '1px dashed #e2e8f0' }}>
          <Typography color="text.secondary">{isPlatform ? '質問が登録されていません。「質問を追加」から登録してください。' : '質問が登録されていません。'}</Typography>
        </Paper>
      ) : (
        <TableContainer component={Paper} elevation={0} sx={{ border: '1px solid #e2e8f0' }}>
          <Table size="small">
            <TableHead>
              <TableRow sx={{ bgcolor: '#f8fafc' }}>
                <TableCell sx={{ fontWeight: 700, width: 60 }}>優先度</TableCell>
                <TableCell sx={{ fontWeight: 700, width: 120 }}>カテゴリ</TableCell>
                <TableCell sx={{ fontWeight: 700, width: 140 }}>職種（空=全共通）</TableCell>
                <TableCell sx={{ fontWeight: 700 }}>質問文</TableCell>
                <TableCell sx={{ fontWeight: 700, width: 80 }}>必須</TableCell>
                {isPlatform && <TableCell sx={{ fontWeight: 700, width: 100 }}>操作</TableCell>}
              </TableRow>
            </TableHead>
            <TableBody>
              {questions.map((q) => (
                <TableRow key={q.id} hover>
                  <TableCell>{q.priority}</TableCell>
                  <TableCell>
                    <Chip label={q.category} size="small" variant="outlined" />
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" color={q.position ? 'text.primary' : 'text.disabled'}>
                      {q.position || '全職種'}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" sx={{ lineHeight: 1.6 }}>{q.question_text}</Typography>
                    {q.evaluation_intent && (
                      <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 0.5 }}>
                        観点: {q.evaluation_intent}
                      </Typography>
                    )}
                  </TableCell>
                  <TableCell>
                    {q.is_required && (
                      <Chip label="必須" size="small" color="error" sx={{ fontWeight: 700 }} />
                    )}
                  </TableCell>
                  {isPlatform && (
                    <TableCell>
                      <Stack direction="row" spacing={0.5}>
                        <Tooltip title="編集">
                          <IconButton size="small" onClick={() => openEdit(q)} aria-label="質問を編集">
                            <EditIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="削除">
                          <IconButton size="small" color="error" onClick={() => setDeleteConfirmId(q.id)} aria-label="質問を削除">
                            <DeleteIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </Stack>
                    </TableCell>
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}

      {/* 作成/編集ダイアログ */}
      <Dialog open={dialogOpen} onClose={() => setDialogOpen(false)} maxWidth="sm" fullWidth aria-labelledby="admin-question-form-title">
        <DialogTitle id="admin-question-form-title">{editingId ? '質問を編集' : '質問を追加'}</DialogTitle>
        <DialogContent>
          <Stack spacing={2.5} sx={{ mt: 1 }}>
            <TextField
              select
              label="カテゴリ *"
              value={form.category}
              onChange={(e) => setForm(f => ({ ...f, category: e.target.value }))}
              size="small"
              fullWidth
            >
              {CATEGORIES.map(c => <MenuItem key={c} value={c}>{c}</MenuItem>)}
            </TextField>
            <TextField
              label="職種（空欄=全職種共通）"
              value={form.position}
              onChange={(e) => setForm(f => ({ ...f, position: e.target.value }))}
              size="small"
              fullWidth
              placeholder="例: バックエンドエンジニア"
              helperText="特定の職種のみに使う場合は入力してください"
            />
            <TextField
              label="質問文 *"
              value={form.question_text}
              onChange={(e) => setForm(f => ({ ...f, question_text: e.target.value }))}
              size="small"
              fullWidth
              multiline
              rows={3}
              placeholder="例: 直近のプロジェクトで最も難しかった技術的課題を教えてください。"
            />
            <TextField
              label="評価したい観点（意図）"
              value={form.evaluation_intent}
              onChange={(e) => setForm(f => ({ ...f, evaluation_intent: e.target.value }))}
              size="small"
              fullWidth
              multiline
              rows={2}
              inputProps={{ maxLength: 300 }}
              placeholder="例: 困難に直面したとき、どう考えて粘り強く取り組んだか"
              helperText={`AI面接官が深掘りの方向を決める参考にします。学生には伝えません（${form.evaluation_intent.length}/300字）`}
            />
            <TextField
              label="優先度（小さいほど先に使われる）"
              type="number"
              value={form.priority}
              onChange={(e) => setForm(f => ({ ...f, priority: parseInt(e.target.value) || 0 }))}
              size="small"
              sx={{ width: 200 }}
            />
            <FormControlLabel
              control={
                <Checkbox
                  checked={form.is_required}
                  onChange={(e) => setForm(f => ({ ...f, is_required: e.target.checked }))}
                />
              }
              label="必須質問（AIが必ず質問する）"
            />
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2 }}>
          <Button onClick={() => setDialogOpen(false)}>キャンセル</Button>
          <Button
            variant="contained"
            onClick={handleSave}
            disabled={saving || !form.category || !form.question_text.trim()}
          >
            {saving ? '保存中...' : '保存'}
          </Button>
        </DialogActions>
      </Dialog>

      {/* AI生成プレビューダイアログ */}
      <Dialog
        open={generateDialogOpen}
        onClose={() => setGenerateDialogOpen(false)}
        maxWidth="md"
        fullWidth
        aria-labelledby="admin-generated-questions-title"
        aria-describedby="admin-generated-questions-description"
      >
        <DialogTitle id="admin-generated-questions-title">AIが生成した面接質問（{generatedQuestions.length}件）</DialogTitle>
        <DialogContent>
          <Typography id="admin-generated-questions-description" variant="body2" color="text.secondary" sx={{ mb: 2 }}>
            企業情報・求人情報をもとにAIが生成しました。追加したい質問を選択してください。
          </Typography>
          <Stack spacing={1}>
            {generatedQuestions.map((q, i) => (
              <Box
                key={i}
                sx={{
                  display: 'flex',
                  alignItems: 'flex-start',
                  gap: 1,
                  p: 1.5,
                  border: '1px solid',
                  borderColor: selectedIndices.has(i) ? 'primary.main' : 'divider',
                  borderRadius: 1,
                  bgcolor: selectedIndices.has(i) ? '#f0f9ff' : 'background.paper',
                  cursor: 'pointer',
                }}
                onClick={() => toggleSelectIndex(i)}
              >
                <Checkbox
                  checked={selectedIndices.has(i)}
                  onChange={() => toggleSelectIndex(i)}
                  onClick={(e) => e.stopPropagation()}
                  size="small"
                  sx={{ mt: -0.5, flexShrink: 0 }}
                />
                <Box flex={1}>
                  <Stack direction="row" spacing={1} sx={{ mb: 0.5 }} flexWrap="wrap">
                    <Chip label={q.category} size="small" color="primary" variant="outlined" />
                    {q.position && <Chip label={q.position} size="small" variant="outlined" />}
                    {q.is_required && <Chip label="必須" size="small" color="error" />}
                    <Chip label={`優先度 ${q.priority}`} size="small" variant="outlined" />
                  </Stack>
                  <Typography variant="body2">{q.question_text}</Typography>
                  {q.evaluation_intent && (
                    <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 0.5 }}>
                      観点: {q.evaluation_intent}
                    </Typography>
                  )}
                </Box>
              </Box>
            ))}
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2, justifyContent: 'space-between' }}>
          <Typography variant="body2" color="text.secondary">
            {selectedIndices.size}件選択中
          </Typography>
          <Stack direction="row" spacing={1}>
            <Button onClick={() => setGenerateDialogOpen(false)} disabled={addingGenerated}>キャンセル</Button>
            <Button
              variant="contained"
              disabled={selectedIndices.size === 0 || addingGenerated}
              onClick={handleAddGenerated}
              startIcon={addingGenerated ? <CircularProgress size={16} color="inherit" /> : undefined}
            >
              {addingGenerated ? '追加中...' : `選択した質問を追加（${selectedIndices.size}件）`}
            </Button>
          </Stack>
        </DialogActions>
      </Dialog>

      {/* 削除確認ダイアログ */}
      <Dialog
        open={deleteConfirmId !== null}
        onClose={() => setDeleteConfirmId(null)}
        maxWidth="xs"
        fullWidth
        aria-labelledby="admin-question-delete-title"
        aria-describedby="admin-question-delete-description"
      >
        <DialogTitle id="admin-question-delete-title">質問を削除しますか？</DialogTitle>
        <DialogContent>
          <Typography id="admin-question-delete-description" variant="body2">この操作は取り消せません。</Typography>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2 }}>
          <Button onClick={() => setDeleteConfirmId(null)}>キャンセル</Button>
          <Button
            variant="contained"
            color="error"
            onClick={() => deleteConfirmId && handleDelete(deleteConfirmId)}
          >
            削除
          </Button>
        </DialogActions>
      </Dialog>
    </AdminFormContainer>
  )
}
