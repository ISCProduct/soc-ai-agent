'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import {
  Chip,
  IconButton,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import EditIcon from '@mui/icons-material/Edit'
import type { Question } from '../types'

/** 登録済みの面接質問の表。操作の列は、システム管理者（isPlatform）のときだけ出す */
export function QuestionTable({
  questions,
  loading,
  isPlatform,
  onEdit,
  onDelete,
}: {
  questions: Question[]
  loading: boolean
  isPlatform: boolean
  onEdit: (q: Question) => void
  onDelete: (id: number) => void
}) {
  return (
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
          {loading ? (
            <TableSkeletonRows rows={3} columns={isPlatform ? 6 : 5} rowHeight={44} label="面接質問を読み込み中" />
          ) : questions.map((q) => (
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
                      <IconButton size="small" onClick={() => onEdit(q)} aria-label="質問を編集">
                        <EditIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title="削除">
                      <IconButton size="small" color="error" onClick={() => onDelete(q.id)} aria-label="質問を削除">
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
  )
}
