import type { Dispatch, SetStateAction } from 'react'
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField } from '@mui/material'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { SCHEDULE_STAGES } from '@/lib/student-theme'
import type { EventFormState } from '../types'

type ScheduleEditDialogProps = {
  open: boolean
  editingId: number | null
  form: EventFormState
  saving: boolean
  error: string | null
  onErrorClose: () => void
  onFormChange: Dispatch<SetStateAction<EventFormState>>
  onClose: () => void
  onSave: () => void
  onDelete: (id: number) => void
}

export function ScheduleEditDialog({
  open, editingId, form, saving, error, onErrorClose, onFormChange, onClose, onSave, onDelete,
}: ScheduleEditDialogProps) {
    {/* 保存中は閉じない（閉じると保存の失敗がダイアログの中に出ても見えない） */}
  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="schedule-event-form-title">
      <DialogTitle id="schedule-event-form-title">{editingId ? 'イベントを編集' : 'イベントを追加'}</DialogTitle>
      <DialogContent>
        {error && (
          <ErrorAlert error={error} sx={{ mt: 1 }} onClose={onErrorClose} />
        )}
        <Stack spacing={2} mt={1}>
          <TextField
            label="企業名"
            required
            value={form.company_name}
            onChange={e => onFormChange(f => ({ ...f, company_name: e.target.value }))}
            fullWidth
          />
          <TextField
            select
            label="選考ステージ"
            value={form.stage}
            onChange={e => onFormChange(f => ({ ...f, stage: e.target.value }))}
            fullWidth
          >
            {SCHEDULE_STAGES.map(stage => (
              <MenuItem key={stage} value={stage}>{stage}</MenuItem>
            ))}
          </TextField>
          <TextField
            label="タイトル（任意）"
            value={form.title}
            onChange={e => onFormChange(f => ({ ...f, title: e.target.value }))}
            fullWidth
          />
          <TextField
            label="日時"
            type="datetime-local"
            required
            value={form.scheduled_at}
            onChange={e => onFormChange(f => ({ ...f, scheduled_at: e.target.value }))}
            fullWidth
            InputLabelProps={{ shrink: true }}
          />
          <TextField
            label="メモ"
            value={form.notes}
            onChange={e => onFormChange(f => ({ ...f, notes: e.target.value }))}
            fullWidth
            multiline
            rows={3}
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        {editingId && (
          <Button
            color="error"
            onClick={() => onDelete(editingId)}
          >
            削除
          </Button>
        )}
        <Box flex={1} />
        <Button onClick={onClose} disabled={saving}>キャンセル</Button>
        <Button variant="contained" onClick={onSave} disabled={saving || !form.company_name.trim() || !form.scheduled_at}>
          {saving ? '保存中...' : '保存'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}
