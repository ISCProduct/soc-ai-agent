import { useCallback, useEffect, useState } from 'react'
import { datetimeLocalToISO, formatLocalDateKey, isoToDatetimeLocal } from '@/lib/datetime-local'
import type { EventFormState, ScheduleEvent } from '../types'

const EMPTY_FORM: EventFormState = {
  company_name: '',
  stage: '書類選考',
  title: '',
  scheduled_at: '',
  notes: '',
}

export function useSchedules(userId: number | null) {
  const [events, setEvents] = useState<ScheduleEvent[]>([])
  const [error, setError] = useState<string | null>(null)
  // 追加・編集ダイアログの保存失敗。画面側の error に出すとダイアログの裏に隠れて見えない
  const [dialogError, setDialogError] = useState<string | null>(null)
  const [loaded, setLoaded] = useState(false)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [form, setForm] = useState<EventFormState>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  // 削除の確認ダイアログで確認中のイベントID。null なら閉じている
  const [deleteTargetId, setDeleteTargetId] = useState<number | null>(null)

  const fetchEvents = useCallback(async () => {
    if (!userId) return
    try {
      const res = await fetch('/api/schedule')
      if (!res.ok) throw new Error('スケジュールの取得に失敗しました')
      const data = await res.json()
      setEvents(Array.isArray(data) ? data : [])
      setError(null)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'スケジュールの取得に失敗しました')
    } finally {
      setLoaded(true)
    }
  }, [userId])

  useEffect(() => {
    fetchEvents()
  }, [fetchEvents])

  const openCreateDialog = (date?: Date) => {
    setEditingId(null)
    setForm({
      ...EMPTY_FORM,
      scheduled_at: date ? `${formatLocalDateKey(date)}T10:00` : '',
    })
    setDialogError(null)
    setDialogOpen(true)
  }

  const openEditDialog = (ev: ScheduleEvent) => {
    setEditingId(ev.id)
    setForm({
      company_name: ev.company_name,
      stage: ev.stage,
      title: ev.title,
      scheduled_at: isoToDatetimeLocal(ev.scheduled_at),
      notes: ev.notes,
    })
    setDialogError(null)
    setDialogOpen(true)
  }

  const saveSchedule = async () => {
    if (!userId) return
    setSaving(true)
    setDialogError(null)
    try {
      const payload = {
        ...form,
        scheduled_at: datetimeLocalToISO(form.scheduled_at),
      }
      const url = editingId
        ? `/api/schedule/${editingId}`
        : `/api/schedule`
      const method = editingId ? 'PUT' : 'POST'
      const res = await fetch(url, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      if (!res.ok) {
        // 応答本文はサーバー内部の文言を含みうるので出さない
        setDialogError('保存できませんでした。入力内容を確かめて、もう一度お試しください')
        return
      }
      setDialogOpen(false)
      await fetchEvents()
    } catch {
      setDialogError('保存できませんでした。通信を確かめてもう一度お試しください')
    } finally {
      setSaving(false)
    }
  }

  // 削除は確認ダイアログで確定するまで実行しない
  const requestDelete = (id: number) => {
    if (!userId) return
    setDeleteTargetId(id)
  }

  const confirmDelete = async () => {
    if (!userId || deleteTargetId === null) return
    const id = deleteTargetId
    // 編集ダイアログから削除した場合も閉じる。失敗時のエラーは画面側に出すため
    setDialogOpen(false)
    try {
      const res = await fetch(`/api/schedule/${id}`, { method: 'DELETE' })
      if (!res.ok && res.status !== 204) throw new Error('削除に失敗しました')
      await fetchEvents()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setDeleteTargetId(null)
    }
  }

  const closeDialog = () => {
    if (!saving) setDialogOpen(false)
  }

  return {
    events,
    error,
    loaded,
    clearError: () => setError(null),
    dialogOpen,
    dialogError,
    editingId,
    form,
    setForm,
    saving,
    openCreateDialog,
    openEditDialog,
    closeDialog,
    saveSchedule,
    deleteTargetId,
    requestDelete,
    cancelDelete: () => setDeleteTargetId(null),
    confirmDelete,
  }
}
