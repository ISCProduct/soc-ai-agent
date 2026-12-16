'use client'

import { useEffect, useState } from 'react'
import { authService } from '@/lib/auth'
import { adminFetchJson, adminPermissionErrorOptions, toAdminErrorMessage } from '@/lib/admin/fetch'
import { EMPTY_FORM, questionToForm, type GeneratedQuestion, type Question, type QuestionForm } from './types'

const DELETE_ERROR = '質問を削除できませんでした'
const DELETE_ERROR_OPTIONS = adminPermissionErrorOptions(
  DELETE_ERROR, 'この質問を削除する権限がありません。',
)

/**
 * 企業の面接質問の取得・追加・編集・削除・AI 生成（SOCAIAGENT-552 で page-content から分けた）。
 * 処理の中身は分ける前と同じ。
 */
export function useInterviewQuestions(id: string) {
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
  const [deleteError, setDeleteError] = useState('')
  const [deleting, setDeleting] = useState(false)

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
    setForm(questionToForm(q))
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

  const openDelete = (qid: number) => {
    setDeleteError('')
    setSuccess('')
    setDeleteConfirmId(qid)
  }

  const handleDelete = async () => {
    if (deleteConfirmId === null || deleting) return
    setDeleting(true)
    setError('')
    setDeleteError('')
    try {
      await adminFetchJson<void>(`/api/admin/companies/${id}/interview-questions/${deleteConfirmId}`, {
        method: 'DELETE',
        headers: authService.getAdminFetchHeaders(),
      }, DELETE_ERROR)
      setSuccess('質問を削除しました')
      setDeleteConfirmId(null)
      fetchQuestions()
    } catch (e) {
      setDeleteError(toAdminErrorMessage(e, DELETE_ERROR_OPTIONS))
    } finally {
      setDeleting(false)
    }
  }

  return {
    companyName,
    questions,
    loading,
    error,
    success,
    setSuccess,
    dialogOpen,
    setDialogOpen,
    editingId,
    form,
    setForm,
    saving,
    deleteConfirmId,
    setDeleteConfirmId,
    deleteError,
    deleting,
    generating,
    generateDialogOpen,
    setGenerateDialogOpen,
    generatedQuestions,
    selectedIndices,
    addingGenerated,
    openCreate,
    openEdit,
    openDelete,
    handleSave,
    handleGenerate,
    toggleSelectIndex,
    handleAddGenerated,
    handleDelete,
  }
}
