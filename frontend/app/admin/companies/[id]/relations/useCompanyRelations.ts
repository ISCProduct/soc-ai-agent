'use client'

import { useEffect, useState } from 'react'
import { authService } from '@/lib/auth'
import { sanitizeRelationDescription, isClearOrganizationName } from '@/lib/relation-labels'
import { INITIAL_MARKET_INFO, parseRelationsPayload, type MarketInfo, type RelationEntry } from './types'

/**
 * 企業の関連企業の取得・下書き・確定保存・強制再取得と、一覧の編集（SOCAIAGENT-552 で page-content から分けた）。
 * 処理の中身は分ける前と同じ。
 */
export function useCompanyRelations(id: string) {
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [aiLoading, setAiLoading] = useState(false)
  const [forceLoading, setForceLoading] = useState(false)
  const [confirmLoading, setConfirmLoading] = useState(false)
  const [previewPending, setPreviewPending] = useState(false)

  const [name, setName] = useState('')
  const [industry, setIndustry] = useState('')
  const [websiteUrl, setWebsiteUrl] = useState('')
  const [relations, setRelations] = useState<RelationEntry[]>([])
  const [marketInfo, setMarketInfo] = useState<MarketInfo>(INITIAL_MARKET_INFO)
  const [sourceType, setSourceType] = useState('')
  const [lastModelUsed, setLastModelUsed] = useState('')
  const [lastFetchConfidence, setLastFetchConfidence] = useState('')
  const [relationsFetchedAt, setRelationsFetchedAt] = useState<string | null>(null)
  const [graphRefreshKey, setGraphRefreshKey] = useState(0)

  const loadCompany = () => {
    fetch(`/api/admin/companies/${id}`, {
      headers: authService.getAdminFetchHeaders(),
    })
      .then((r) => r.json())
      .then((data) => {
        setName(data.name || '')
        setIndustry(data.industry || '')
        setWebsiteUrl(data.website_url || '')
        setRelationsFetchedAt(data.relations_fetched_at || null)
        setPreviewPending(false)
      })
      .catch(() => setError('企業情報の取得に失敗しました'))
  }

  const applyRelationsPayload = (data: Record<string, unknown>) => {
    const patch = parseRelationsPayload(data)
    if (patch.relations) setRelations(patch.relations)
    if (patch.marketInfo) setMarketInfo(patch.marketInfo)
    if (patch.source) setSourceType(patch.source)
    if (patch.modelUsed) setLastModelUsed(patch.modelUsed)
    if (patch.confidence) setLastFetchConfidence(patch.confidence)
  }

  const loadSavedRelations = () => {
    fetch(`/api/admin/companies/${id}/fetch-relations?cache_only=true`, {
      method: 'POST',
      headers: authService.getAdminFetchHeaders(),
    })
      .then((r) => (r.ok ? r.json() : null))
      .then((data: Record<string, unknown> | null) => {
        if (data) applyRelationsPayload(data)
      })
      .catch(() => {
        // 保存済みが無い場合は空のまま
      })
  }

  useEffect(() => {
    loadCompany()
    loadSavedRelations()
  }, [id])

  const handleAiFetch = async () => {
    if (!name.trim()) return
    setAiLoading(true)
    setError('')
    setSuccess('')
    try {
      const res = await fetch('/api/admin/companies/web-search-relations', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify({ name, website_url: websiteUrl }),
      })
      const data = (await res.json().catch(() => ({}))) as Record<string, unknown>
      if (!res.ok) {
        setError(
          (typeof data.error === 'string' && data.error) ||
            '関係情報の取得に失敗しました。時間をおいて再度お試しください。',
        )
        return
      }
      applyRelationsPayload(data)
      setPreviewPending(true)
      setSuccess('プレビュー取得が完了しました。内容を確認・修正してから「確定して保存」してください。')
    } catch {
      setError('関係情報の取得中に通信エラーが発生しました。時間をおいて再度お試しください。')
    } finally {
      setAiLoading(false)
    }
  }

  const handleForceFetchAndSave = async () => {
    setForceLoading(true)
    setError('')
    setSuccess('')
    try {
      const res = await fetch(`/api/admin/companies/${id}/fetch-relations?force=true`, {
        method: 'POST',
        headers: authService.getAdminFetchHeaders(),
      })
      const data = (await res.json().catch(() => ({}))) as Record<string, unknown>
      if (!res.ok) {
        setError(
          (typeof data.error === 'string' && data.error) ||
            '強制再取得に失敗しました。時間をおいて再度お試しください。',
        )
        return
      }
      applyRelationsPayload(data)
      loadCompany()
      setGraphRefreshKey((k) => k + 1)
      if (data.budget_exceeded) {
        setSuccess('月次の情報取得上限に達しているため、保存済みの情報のみ表示しています。コスト画面を確認するか、時間をおいて再度お試しください。')
      } else if (data.from_cache && data.skip_reason === 'ttl') {
        setSuccess('最近取得した情報があるため、保存済みの内容を表示しています。最新にしたい場合は「最新の情報に更新」を使ってください。')
      } else {
        setSuccess(`関連企業情報を更新して保存しました（${data.saved_count ?? 0}件）。`)
      }
    } catch {
      setError('強制再取得中に通信エラーが発生しました。時間をおいて再度お試しください。')
    } finally {
      setForceLoading(false)
    }
  }

  const handleConfirmSave = async () => {
    setConfirmLoading(true)
    setError('')
    setSuccess('')
    try {
      const excludedCount = relations.filter((r) => !isClearOrganizationName(r.name || '')).length
      const clearRelations = relations
        .filter((r) => isClearOrganizationName(r.name || ''))
        .map((r) => ({
          ...r,
          description: sanitizeRelationDescription(r.description || ''),
        }))
      const res = await fetch(`/api/admin/companies/${id}/confirm-relations`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify({
          relations: clearRelations,
          market_info: marketInfo,
          source: sourceType,
          model_used: lastModelUsed,
          confidence: lastFetchConfidence,
        }),
      })
      const data = (await res.json().catch(() => ({}))) as Record<string, unknown>
      if (!res.ok) {
        setError(
          (typeof data.error === 'string' && data.error) ||
            '確定保存に失敗しました。時間をおいて再度お試しください。',
        )
        return
      }
      applyRelationsPayload(data)
      loadCompany()
      setGraphRefreshKey((k) => k + 1)
      const excludedNote =
        excludedCount > 0
          ? `（曖昧な社名 ${excludedCount} 件は保存対象外としました）`
          : ''
      setSuccess(`内容を確定して保存しました（${data.saved_count ?? 0}件）${excludedNote}。`)
      setPreviewPending(false)
    } catch {
      setError('確定保存中に通信エラーが発生しました。時間をおいて再度お試しください。')
    } finally {
      setConfirmLoading(false)
    }
  }

  const updateRelation = (index: number, patch: Partial<RelationEntry>) => {
    setRelations((prev) => prev.map((r, i) => (i === index ? { ...r, ...patch } : r)))
  }

  const addRelation = () => {
    setRelations((prev) => [...prev, { name: '', relation_type: 'business_partner', description: '' }])
  }

  const removeRelation = (index: number) => {
    setRelations((prev) => prev.filter((_, i) => i !== index))
  }

  return {
    error,
    success,
    setSuccess,
    aiLoading,
    forceLoading,
    confirmLoading,
    busy: aiLoading || forceLoading || confirmLoading,
    previewPending,
    name,
    industry,
    relations,
    marketInfo,
    setMarketInfo,
    sourceType,
    lastModelUsed,
    lastFetchConfidence,
    relationsFetchedAt,
    graphRefreshKey,
    handleAiFetch,
    handleForceFetchAndSave,
    handleConfirmSave,
    updateRelation,
    addRelation,
    removeRelation,
  }
}
