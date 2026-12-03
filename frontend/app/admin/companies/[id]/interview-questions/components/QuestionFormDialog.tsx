'use client'

import type { Dispatch, SetStateAction } from 'react'
import {
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  MenuItem,
  Stack,
  TextField,
} from '@mui/material'
import { CATEGORIES, type QuestionForm } from '../types'

/** 面接質問の追加・編集のダイアログ */
export function QuestionFormDialog({
  open,
  editing,
  form,
  setForm,
  saving,
  onClose,
  onSave,
}: {
  open: boolean
  /** 編集中なら true（見出しが「質問を編集」になる） */
  editing: boolean
  form: QuestionForm
  setForm: Dispatch<SetStateAction<QuestionForm>>
  saving: boolean
  onClose: () => void
  onSave: () => void
}) {
  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="admin-question-form-title">
      <DialogTitle id="admin-question-form-title">{editing ? '質問を編集' : '質問を追加'}</DialogTitle>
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
        <Button onClick={onClose}>キャンセル</Button>
        <Button
          variant="contained"
          onClick={onSave}
          disabled={saving || !form.category || !form.question_text.trim()}
        >
          {saving ? '保存中...' : '保存'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}
