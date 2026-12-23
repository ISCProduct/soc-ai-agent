'use client'

import {
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography,
} from '@mui/material'
import type { GeneratedQuestion } from '../types'

/** AI が生成した面接質問のプレビュー。選んだ質問だけを追加する */
export function GeneratedQuestionsDialog({
  open,
  questions,
  selectedIndices,
  onToggle,
  adding,
  onClose,
  onAdd,
}: {
  open: boolean
  questions: GeneratedQuestion[]
  selectedIndices: Set<number>
  onToggle: (index: number) => void
  adding: boolean
  onClose: () => void
  onAdd: () => void
}) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      maxWidth="md"
      fullWidth
      aria-labelledby="admin-generated-questions-title"
      aria-describedby="admin-generated-questions-description"
    >
      <DialogTitle id="admin-generated-questions-title">AIが生成した面接質問（{questions.length}件）</DialogTitle>
      <DialogContent>
        <Typography id="admin-generated-questions-description" variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          企業情報・求人情報をもとにAIが生成しました。追加したい質問を選択してください。
        </Typography>
        <Stack spacing={1}>
          {questions.map((q, i) => (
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
              onClick={() => onToggle(i)}
            >
              <Checkbox
                checked={selectedIndices.has(i)}
                onChange={() => onToggle(i)}
                onClick={(e) => e.stopPropagation()}
                size="small"
                // 何を選ぶチェックかを、質問文で読み上げる（SOCAIAGENT-1021）
                inputProps={{ 'aria-labelledby': `generated-question-${i}` }}
                sx={{ mt: -0.5, flexShrink: 0 }}
              />
              <Box flex={1}>
                <Stack direction="row" spacing={1} sx={{ mb: 0.5 }} flexWrap="wrap">
                  <Chip label={q.category} size="small" color="primary" variant="outlined" />
                  {q.position && <Chip label={q.position} size="small" variant="outlined" />}
                  {q.is_required && <Chip label="必須" size="small" color="error" />}
                  <Chip label={`優先度 ${q.priority}`} size="small" variant="outlined" />
                </Stack>
                <Typography variant="body2" id={`generated-question-${i}`}>{q.question_text}</Typography>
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
          <Button onClick={onClose} disabled={adding}>キャンセル</Button>
          <Button
            variant="contained"
            disabled={selectedIndices.size === 0 || adding}
            onClick={onAdd}
            startIcon={adding ? <CircularProgress size={16} color="inherit" /> : undefined}
          >
            {adding ? '追加中...' : `選択した質問を追加（${selectedIndices.size}件）`}
          </Button>
        </Stack>
      </DialogActions>
    </Dialog>
  )
}
