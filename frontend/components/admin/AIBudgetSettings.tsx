'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  MenuItem,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { authService } from '@/lib/auth'

type BudgetScope = 'user' | 'school'

type BudgetSetting = {
  id: number
  scope: BudgetScope
  scope_id: number
  daily_limit_usd: number
  monthly_limit_usd: number
  daily_used_usd: number
  monthly_used_usd: number
}

type BudgetListResponse = {
  settings?: BudgetSetting[]
  total?: number
  limit?: number
  offset?: number
  error?: string
}
type BudgetActionResponse = { error?: string }
const PAGE_LIMIT = 50
const DELETE_RETRY_HINT = '時間をおいて、もう一度解除してください。'

async function readBudgetResponse<T extends BudgetListResponse | BudgetActionResponse>(
  response: Response,
): Promise<T> {
  const raw = await response.text()
  if (!raw.trim() && response.ok) return {} as T
  let data: T
  try {
    data = JSON.parse(raw) as T
  } catch {
    throw new Error(raw || `リクエストに失敗しました (${response.status})`)
  }
  if (!response.ok) {
    throw new Error(data.error || `リクエストに失敗しました (${response.status})`)
  }
  return data
}

function scopeName(scope: BudgetScope): string {
  return scope === 'user' ? '利用者' : '学校'
}

function scopeLabel(setting: Pick<BudgetSetting, 'scope' | 'scope_id'>): string {
  return `${scopeName(setting.scope)}ID ${setting.scope_id}`
}

function limitLabel(limit: number, used: number): string {
  return limit > 0 ? `$${used.toFixed(2)} / $${limit.toFixed(2)}` : `$${used.toFixed(2)}（上限なし）`
}

export function AIBudgetSettings() {
  const [settings, setSettings] = useState<BudgetSetting[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [scope, setScope] = useState<BudgetScope>('user')
  const [scopeID, setScopeID] = useState('')
  const [dailyLimit, setDailyLimit] = useState('')
  const [monthlyLimit, setMonthlyLimit] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const requestID = useRef(0)
  // 解除の確認ダイアログで確認中の設定。null なら閉じている（SOCAIAGENT-731）
  const [deleteTarget, setDeleteTarget] = useState<BudgetSetting | null>(null)
  // 解除した行は一覧の取り直しで消えるので、フォーカスを結果のメッセージ（role="status"）へ移す
  const statusRef = useRef<HTMLDivElement>(null)
  const focusStatusAfterDelete = useRef(false)
  // 解除に失敗したら、エラーのメッセージへフォーカスを移す。メッセージはカードの一番上に出るので、
  // 表の下のほうで操作していると画面の外になるため（SOCAIAGENT-841）
  const errorRef = useRef<HTMLDivElement>(null)
  const focusErrorAfterDelete = useRef(false)

  const fetchSettings = useCallback(async (requestedOffset = 0) => {
    const currentRequestID = ++requestID.current
    setLoading(true)
    setError('')
    try {
      const params = new URLSearchParams({ limit: String(PAGE_LIMIT), offset: String(requestedOffset) })
      const response = await fetch(`/api/admin/ai-budgets?${params.toString()}`, {
        headers: authService.getAdminFetchHeaders(),
        cache: 'no-store',
      })
      const data = await readBudgetResponse<BudgetListResponse>(response)
      if (currentRequestID === requestID.current) {
        setSettings(data.settings ?? [])
        setTotal(data.total ?? 0)
        setOffset(data.offset ?? requestedOffset)
      }
    } catch (err: unknown) {
      if (currentRequestID === requestID.current) {
        setError(err instanceof Error ? err.message : '予算設定を取得できませんでした')
      }
    } finally {
      if (currentRequestID === requestID.current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    void fetchSettings(0)
  }, [fetchSettings])

  useEffect(() => {
    if (!focusStatusAfterDelete.current || deleteTarget !== null || loading) return
    focusStatusAfterDelete.current = false
    statusRef.current?.focus()
  }, [deleteTarget, loading])

  useEffect(() => {
    if (!focusErrorAfterDelete.current || deleteTarget !== null) return
    focusErrorAfterDelete.current = false
    errorRef.current?.focus()
  }, [deleteTarget])

  // 「解除」を押してダイアログを開くときは、前回の解除の後に残ったフォーカスの印を消す。
  // 一覧の読み直しの途中で開いてキャンセルすると、「解除」ボタンではなく前回のメッセージへフォーカスが移っていた（SOCAIAGENT-841）
  const openDeleteDialog = (setting: BudgetSetting) => {
    focusStatusAfterDelete.current = false
    focusErrorAfterDelete.current = false
    setDeleteTarget(setting)
  }

  const saveSetting = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const id = Number(scopeID)
    const daily = Number(dailyLimit)
    const monthly = Number(monthlyLimit)
    const validLimit = (value: string, numeric: number) =>
      /^\d{1,6}(?:\.\d{1,6})?$/.test(value.trim()) && numeric <= 999999.999999
    if (!Number.isSafeInteger(id) || id <= 0 || !Number.isFinite(daily) || daily < 0 ||
      !Number.isFinite(monthly) || monthly < 0 ||
      !validLimit(dailyLimit, daily) || !validLimit(monthlyLimit, monthly)) {
      setError('対象IDは正の整数、上限額は0〜999,999.999999の範囲で小数6桁以内にしてください')
      return
    }

    setSaving(true)
    setError('')
    setMessage('')
    try {
      const response = await fetch('/api/admin/ai-budgets', {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify({
          scope,
          scope_id: id,
          daily_limit_usd: daily,
          monthly_limit_usd: monthly,
        }),
      })
      await readBudgetResponse<BudgetActionResponse>(response)
      setMessage('AI利用上限を保存しました')
      await fetchSettings(offset)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'AI利用上限を保存できませんでした')
    } finally {
      setSaving(false)
    }
  }

  const deleteSetting = async (setting: BudgetSetting) => {
    setError('')
    setMessage('')
    try {
      const params = new URLSearchParams({
        scope: setting.scope,
        scope_id: String(setting.scope_id),
      })
      const response = await fetch(`/api/admin/ai-budgets?${params}`, {
        method: 'DELETE',
        headers: authService.getAdminFetchHeaders(),
      })
      await readBudgetResponse<BudgetActionResponse>(response)
    } catch (err: unknown) {
      // どの対象の解除に失敗したかが分かるよう、対象を先に書き、次にすることを添える（SOCAIAGENT-841）
      setError(`${scopeLabel(setting)}：${err instanceof Error ? err.message : 'AI利用上限を解除できませんでした'} ${DELETE_RETRY_HINT}`)
      focusErrorAfterDelete.current = true
      return
    }
    // 無い設定の解除も 204（成功）になる。ほかの管理者が先に解除していても、ここへ来て一覧を読み直し、行が消える
    setMessage('AI利用上限を解除しました')
    focusStatusAfterDelete.current = true
    // 一覧の取り直しは待たない（ダイアログは解除の API が終わった時点で閉じる）
    void fetchSettings(settings.length === 1 && offset > 0 ? Math.max(0, offset - PAGE_LIMIT) : offset)
  }

  // 以前は shadcn/ui（Tailwind）で作っていた。他の管理画面と同じ MUI にそろえた（SOCAIAGENT-532）
  return (
    <Card variant="outlined" sx={{ mb: 3 }}>
      <CardContent sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
        <Box>
          <Typography variant="subtitle1" component="h2" fontWeight={700}>
            AI利用予算ブレーカー
          </Typography>
          <Typography variant="body2" color="text.secondary">
            0ドルは上限なしです。日次は毎日0時、月次は毎月1日0時（日本時間）に戻ります。同時に実行された分だけ上限を少し超えることがあります。利用額が日次または月次上限に達すると、新しいAIリクエストを停止します。
          </Typography>
        </Box>
        {error && <Alert ref={errorRef} tabIndex={-1} severity="error">{error}</Alert>}
        {message && (
          <Alert ref={statusRef} tabIndex={-1} role="status" severity="success">
            {message}
          </Alert>
        )}

        <Box
          component="form"
          onSubmit={saveSetting}
          sx={{
            display: 'grid',
            gap: 1.5,
            gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, 1fr)', lg: 'repeat(5, 1fr)' },
            alignItems: 'end',
          }}
        >
          <TextField
            select
            label="対象"
            value={scope}
            onChange={(event) => setScope(event.target.value as BudgetScope)}
          >
            <MenuItem value="user">利用者</MenuItem>
            <MenuItem value="school">学校</MenuItem>
          </TextField>
          <TextField
            label={`${scopeName(scope)}ID`}
            type="number"
            required
            value={scopeID}
            onChange={(event) => setScopeID(event.target.value)}
            inputProps={{ min: 1, step: 1 }}
          />
          <TextField
            label="日次上限 (USD)"
            type="number"
            required
            value={dailyLimit}
            onChange={(event) => setDailyLimit(event.target.value)}
            inputProps={{ min: 0, step: 0.000001, max: 999999.999999 }}
          />
          <TextField
            label="月次上限 (USD)"
            type="number"
            required
            value={monthlyLimit}
            onChange={(event) => setMonthlyLimit(event.target.value)}
            inputProps={{ min: 0, step: 0.000001, max: 999999.999999 }}
          />
          <Button type="submit" variant="contained" disabled={saving} sx={{ height: 56 }}>
            {saving ? '保存中...' : '上限を保存'}
          </Button>
        </Box>

        <AdminTableWrapper containerProps={{ sx: { border: 1, borderColor: 'divider', borderRadius: 1 } }}>
          <TableHead>
            <TableRow>
              <TableCell>対象</TableCell>
              <TableCell>ID</TableCell>
              <TableCell>日次（利用 / 上限）</TableCell>
              <TableCell>月次（利用 / 上限）</TableCell>
              <TableCell>操作</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {settings.map((setting) => (
              <TableRow key={`${setting.scope}-${setting.scope_id}`}>
                <TableCell>{scopeName(setting.scope)}</TableCell>
                <TableCell>{setting.scope_id}</TableCell>
                <TableCell>{limitLabel(setting.daily_limit_usd, setting.daily_used_usd)}</TableCell>
                <TableCell>{limitLabel(setting.monthly_limit_usd, setting.monthly_used_usd)}</TableCell>
                <TableCell>
                  <Button size="small" color="error" onClick={() => openDeleteDialog(setting)}>
                    解除
                  </Button>
                </TableCell>
              </TableRow>
            ))}
            {!loading && settings.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} align="center" sx={{ color: 'text.secondary', py: 2.5 }}>
                  予算上限は設定されていません
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </AdminTableWrapper>
        {total > PAGE_LIMIT && (
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1.5 }}>
            <Typography variant="body2" component="span" aria-live="polite">
              {offset + 1}〜{Math.min(offset + settings.length, total)}件 / {total}件
            </Typography>
            <Box sx={{ display: 'flex', gap: 1 }}>
              <Button
                variant="outlined"
                size="small"
                onClick={() => void fetchSettings(Math.max(0, offset - PAGE_LIMIT))}
                disabled={loading || offset === 0}
                aria-label="前の予算設定ページ"
              >
                前へ
              </Button>
              <Button
                variant="outlined"
                size="small"
                onClick={() => void fetchSettings(offset + PAGE_LIMIT)}
                disabled={loading || offset + PAGE_LIMIT >= total}
                aria-label="次の予算設定ページ"
              >
                次へ
              </Button>
            </Box>
          </Box>
        )}
        {/* 解除は、この確認ダイアログで確定してから実行する。失敗は画面の上の role="alert" で知らせる */}
        <ConfirmDialog
          open={deleteTarget !== null}
          title="AI利用上限を解除"
          message={
            deleteTarget
              ? `${scopeLabel(deleteTarget)} のAI利用上限（日次・月次）を解除します。解除すると、この対象に設定した上限ではAIリクエストを止めなくなります。よろしいですか？`
              : ''
          }
          confirmLabel="解除する"
          destructive
          onConfirm={async () => {
            if (!deleteTarget) return
            try {
              await deleteSetting(deleteTarget)
            } finally {
              setDeleteTarget(null)
            }
          }}
          onCancel={() => setDeleteTarget(null)}
        />
        {loading && (
          <Typography role="status" variant="body2" color="text.secondary">
            設定を読み込んでいます...
          </Typography>
        )}
        {!loading && error && (
          <Box>
            <Button size="small" onClick={() => void fetchSettings()}>
              設定を再読み込み
            </Button>
          </Box>
        )}
      </CardContent>
    </Card>
  )
}
