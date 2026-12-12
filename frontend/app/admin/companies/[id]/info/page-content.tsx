'use client'

import { useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { useParams } from 'next/navigation'
import {
  Alert,
  Button,
  CircularProgress,
  Divider,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { formatDateTime } from '@/lib/i18n/format'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { infoFieldEnabled, resolveIndustryFieldProfile } from '@/lib/admin/company-field-profile'
import { AdminFormContainer } from '@/components/admin/AdminFormContainer'
import { CompanyAspectTabs } from '@/components/admin/CompanyAspectTabs'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { WORK_STYLE_OPTIONS } from '@/lib/admin/company-form'
import {
  companyInfoFormReducer,
  INITIAL_COMPANY_INFO_FORM,
  type CompanyInfoForm,
} from '@/lib/admin/company-info-form'
import { CompanyUsersPanel } from '@/components/admin/CompanyUsersPanel'
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import {
  COMPANY_LOAD_ERROR,
  COMPANY_LOAD_ERROR_OPTIONS,
  COMPANY_SAVE_ERROR,
  COMPANY_SAVE_ERROR_OPTIONS,
  COMPANY_SAVE_TIMEOUT_MS,
  loadErrorText,
} from '@/lib/admin/company-load-error'

export default function PageContent() {
  const params = useParams()
  const id = params.id as string

  // 企業マスタは全校共有のため、保存（PUT）と掲載状態の変更はシステム管理者のみ（API も 403 を返す）
  const [isPlatform, setIsPlatform] = useState(false)

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user?.is_admin && !user?.is_staff) window.location.href = '/'
  }, [])

  useEffect(() => {
    getAdminSchoolAccess()
      .then((access) => setIsPlatform(!access.restricted))
      .catch(() => setIsPlatform(false))
  }, [])

  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [aiLoading, setAiLoading] = useState(false)
  const [forceLoading, setForceLoading] = useState(false)
  const [confirmLoading, setConfirmLoading] = useState(false)
  const [previewPending, setPreviewPending] = useState(false)

  // 入力欄の値は1つの reducer にまとめる（以前は項目ごとに useState が約30個あった。SOCAIAGENT-540）
  const [form, dispatch] = useReducer(companyInfoFormReducer, INITIAL_COMPANY_INFO_FORM)
  const setField = <K extends keyof CompanyInfoForm>(field: K, value: CompanyInfoForm[K]) =>
    dispatch({ type: 'set', field, value } as Parameters<typeof dispatch>[0])
  const {
    name, description, industry, location, websiteUrl, foundedYear, employeeCount,
    mainBusiness, culture, workStyle, techStack, welfareDetails, sourceType, sourceUrl,
    dataStatus, isProvisional, infoFetchedAt, techFetchedAt, relationsFetchedAt,
    lastModelUsed, promptVersion, lastFetchConfidence,
  } = form

  // 読み込みに失敗している間は保存させない（空の入力欄のまま保存すると企業データを空で上書きする。SOCAIAGENT-928）
  const [loadError, setLoadError] = useState('')
  // 一度でも読み込めたか。初回の読み込みが終わるまでは入力欄を出さない
  const [loaded, setLoaded] = useState(false)
  // 後から届いた古い応答で上書きしないよう、最新の呼び出しだけ反映する（id 変更時も）
  const loadSeqRef = useRef(0)

  const loadCompany = () => {
    const seq = ++loadSeqRef.current
    adminFetchJson<Record<string, unknown> | null>(
      `/api/admin/companies/${id}`,
      { headers: authService.getAdminFetchHeaders() },
      COMPANY_LOAD_ERROR,
    )
      .then((data) => {
        if (seq !== loadSeqRef.current) return
        // 200 でも本文が空・null なら企業データとして扱わない
        if (!data || typeof data !== 'object') throw new Error('empty company response')
        dispatch({ type: 'loaded', data })
        setPreviewPending(false)
        setLoadError('')
        setLoaded(true)
      })
      .catch((e: unknown) => {
        if (seq === loadSeqRef.current) setLoadError(toAdminErrorMessage(e, COMPANY_LOAD_ERROR_OPTIONS))
      })
  }

  useEffect(() => {
    setLoaded(false)
    setLoadError('')
    loadCompany()
  }, [id])

  const handleAiFetch = async () => {
    if (!name.trim()) return
    setAiLoading(true)
    setError('')
    setSuccess('')
    try {
      const res = await fetch('/api/admin/companies/web-search', {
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
            '企業情報の取得に失敗しました。時間をおいて再度お試しください。',
        )
        return
      }
      dispatch({ type: 'payload', data })
      setPreviewPending(true)
      setSuccess('プレビュー取得が完了しました。内容を確認・修正してから「確定して保存」してください。')
    } catch {
      setError('企業情報の取得中に通信エラーが発生しました。時間をおいて再度お試しください。')
    } finally {
      setAiLoading(false)
    }
  }

  const handleForceFetchAndSave = async () => {
    // 読み直し失敗中は DB 更新付きの再取得をさせない（SOCAIAGENT-928）
    if (loadError) return
    setForceLoading(true)
    setError('')
    setSuccess('')
    try {
      const res = await fetch(`/api/admin/companies/${id}/fetch-info?force=true`, {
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
      dispatch({ type: 'payload', data })
      loadCompany()
      if (data.budget_exceeded) {
        setSuccess('月次 Search 予算超過のため、既存キャッシュのみ返却しました（新規 Search なし）。コスト画面を確認してください。')
      } else if (data.from_cache && data.skip_reason === 'ttl') {
        setSuccess('TTL 内のためキャッシュを返却しました。再取得する場合は「強制再取得して保存」を使ってください。')
      } else {
        setSuccess('DBへ強制再取得・保存しました。')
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
      const res = await fetch(`/api/admin/companies/${id}/confirm-info`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify({
          description,
          industry,
          location,
          website_url: websiteUrl,
          founded_year: foundedYear ? parseInt(foundedYear, 10) : 0,
          employee_count: employeeCount ? parseInt(employeeCount, 10) : 0,
          main_business: mainBusiness,
          culture,
          work_style: workStyle,
          tech_stack: techStack,
          welfare_details: welfareDetails,
          source: sourceType,
          source_url: sourceUrl,
          model_used: lastModelUsed,
          confidence: lastFetchConfidence,
          prompt_version: promptVersion,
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
      dispatch({ type: 'payload', data })
      loadCompany()
      setSuccess('プレビュー内容を確定して保存しました。')
    } catch {
      setError('確定保存中に通信エラーが発生しました。時間をおいて再度お試しください。')
    } finally {
      setConfirmLoading(false)
    }
  }

  const handleSave = async () => {
    setError('')
    setSuccess('')
    try {
      await adminFetchJson(`/api/admin/companies/${id}`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify({
          name,
          description,
          industry,
          location,
          website_url: websiteUrl,
          founded_year: foundedYear ? parseInt(foundedYear, 10) : undefined,
          employee_count: employeeCount ? parseInt(employeeCount, 10) : undefined,
          main_business: mainBusiness,
          culture,
          work_style: workStyle,
          tech_stack: techStack,
          welfare_details: welfareDetails,
          source_type: sourceType,
          source_url: sourceUrl,
          ...(isPlatform ? { is_provisional: isProvisional, data_status: dataStatus } : {}),
        }),
      }, COMPANY_SAVE_ERROR, COMPANY_SAVE_TIMEOUT_MS)
    } catch (e: unknown) {
      setError(toAdminErrorMessage(e, COMPANY_SAVE_ERROR_OPTIONS))
      return
    }
    setPreviewPending(false)
    setSuccess('保存しました')
  }

  const isLowTrust =
    lastFetchConfidence === 'low' ||
    sourceType === 'llm_web_search' ||
    sourceType === 'ai_knowledge' ||
    sourceType === 'llm_extract'

  const formatTs = (v: string | null) => {
    if (!v) return '未取得'
    const d = new Date(v)
    return Number.isNaN(d.getTime()) ? v : formatDateTime(d)
  }

  const profile = useMemo(() => resolveIndustryFieldProfile(industry), [industry])
  const show = (key: Parameters<typeof infoFieldEnabled>[1]) => infoFieldEnabled(profile, key)

  return (
    <AdminFormContainer
      // 初回の読み込み前・失敗中は、読めていない企業名・業種から作った見出しや案内を出さない（SOCAIAGENT-928）
      title={loaded ? `${name || '企業'}（会社概要）` : '会社概要'}
      description={
        loaded
          ? `会社の基本情報を確認・編集します。業種「${profile.label}」に合わせて、関連する入力画面が変わります。`
          : '会社の基本情報を確認・編集します。'
      }
      maxWidth={900}
      backLabel="企業一覧に戻る"
      backHref="/admin/companies"
    >
      <CompanyAspectTabs companyId={id} active="info" industry={industry} />
      <ErrorAlert
        error={loadErrorText(loadError, loaded)}
        action={<Button color="inherit" size="small" onClick={loadCompany}>再読み込み</Button>}
      />
      <ErrorAlert error={error} />
      {success && <Alert severity="success" sx={{ mb: 2 }}>{success}</Alert>}
      {isLowTrust && (
        <Alert severity="warning" sx={{ mb: 2 }}>
          出典の信頼度が低めです。公式サイトURLを設定してから、もう一度取得してください。
        </Alert>
      )}
      {previewPending && (
        <Alert severity="info" sx={{ mb: 2 }}>
          まだ下書きの取得結果です。内容を確認してから「確定して保存」を押してください。
        </Alert>
      )}
      {dataStatus === 'published' && (
        <Alert severity="success" sx={{ mb: 2 }}>
          この企業は公開中です。公開したまま情報を更新できます。
        </Alert>
      )}
      {loaded && !profile.techAspectEnabled && (
        <Alert severity="info" sx={{ mb: 2 }}>
          この業種では「技術情報」の登録は不要です。会社概要と関連企業を確認すれば公開準備ができます。
        </Alert>
      )}

      {!loaded && !loadError && <CircularProgress aria-label="企業情報を読み込み中" sx={{ display: 'block', mx: 'auto', my: 4 }} />}
      {loaded && (
      <Stack spacing={2}>
        <TextField label="企業名" value={name} onChange={(e) => setField('name', e.target.value)} required />

        <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
          <Button
            variant="outlined"
            color="secondary"
            onClick={handleAiFetch}
            disabled={!name.trim() || aiLoading || forceLoading}
            startIcon={aiLoading ? <CircularProgress size={14} color="inherit" /> : null}
          >
            {aiLoading ? '取得中...' : 'プレビュー取得（未保存）'}
          </Button>
          <Button
            variant="contained"
            color="primary"
            size="small"
            onClick={handleConfirmSave}
            disabled={!previewPending || confirmLoading || !name.trim() || Boolean(loadError)}
            startIcon={confirmLoading ? <CircularProgress size={14} color="inherit" /> : null}
          >
            {confirmLoading ? '確定中...' : '確定して保存'}
          </Button>
          <Button
            variant="outlined"
            onClick={handleForceFetchAndSave}
            disabled={forceLoading || aiLoading || Boolean(loadError)}
            startIcon={forceLoading ? <CircularProgress size={14} color="inherit" /> : null}
          >
            {forceLoading ? '再取得中...' : '強制再取得して保存'}
          </Button>
        </Stack>

        <Typography variant="body2" color="text.secondary">
          最終取得: 会社概要 {formatTs(infoFetchedAt)}
          {profile.techAspectEnabled ? ` ／ ${profile.techAspectLabel} ${formatTs(techFetchedAt)}` : ''}
          {' ／ '}関連企業 {formatTs(relationsFetchedAt)}
        </Typography>

        <Divider />

        {show('description') && (
          <TextField
            label="企業概要"
            value={description}
            onChange={(e) => setField('description', e.target.value)}
            multiline
            minRows={2}
          />
        )}
        {show('industry') && (
          <TextField
            label="業種"
            value={industry}
            onChange={(e) => setField('industry', e.target.value)}
            helperText={`判定中のプロファイル: ${profile.label}${profile.techAspectEnabled ? `（「${profile.techAspectLabel}」タブあり）` : '（技術タブなし）'}`}
          />
        )}
        {show('location') && (
          <TextField label="所在地" value={location} onChange={(e) => setField('location', e.target.value)} />
        )}
        {show('website_url') && (
          <TextField label="公式サイトURL" value={websiteUrl} onChange={(e) => setField('websiteUrl', e.target.value)} />
        )}
        {(show('founded_year') || show('employee_count')) && (
          <Stack direction="row" spacing={2}>
            {show('founded_year') && (
              <TextField
                label="設立年"
                value={foundedYear}
                onChange={(e) => setField('foundedYear', e.target.value)}
                type="number"
                sx={{ flex: 1 }}
              />
            )}
            {show('employee_count') && (
              <TextField
                label="従業員数"
                value={employeeCount}
                onChange={(e) => setField('employeeCount', e.target.value)}
                type="number"
                sx={{ flex: 1 }}
                helperText="取得時は連結を優先し、単体／連結を保存します"
              />
            )}
          </Stack>
        )}
        {show('main_business') && (
          <TextField
            label="主要事業内容"
            value={mainBusiness}
            onChange={(e) => setField('mainBusiness', e.target.value)}
            multiline
            minRows={2}
          />
        )}
        {show('culture') && (
          <TextField
            label="企業文化"
            value={culture}
            onChange={(e) => setField('culture', e.target.value)}
            multiline
            minRows={2}
          />
        )}
        {show('work_style') && (
          <TextField
            select
            label="勤務スタイル"
            value={workStyle}
            onChange={(e) => setField('workStyle', e.target.value)}
          >
            <MenuItem value="">未設定</MenuItem>
            {WORK_STYLE_OPTIONS.map((opt) => (
              <MenuItem key={opt} value={opt}>{opt}</MenuItem>
            ))}
          </TextField>
        )}
        {show('tech_stack') && (
          <TextField
            label="技術スタック"
            value={techStack}
            onChange={(e) => setField('techStack', e.target.value)}
            placeholder="例: Go, TypeScript, React"
            multiline
            minRows={1}
          />
        )}
        {show('welfare_details') && (
          <TextField
            label="福利厚生"
            value={welfareDetails}
            onChange={(e) => setField('welfareDetails', e.target.value)}
            multiline
            minRows={2}
          />
        )}

        <Divider />

        <TextField select label="出典タイプ" value={sourceType} onChange={(e) => setField('sourceType', e.target.value)}>
          <MenuItem value="official">公式サイト</MenuItem>
          <MenuItem value="job_site">就活/転職サイト</MenuItem>
          <MenuItem value="gbizinfo">gBizINFO</MenuItem>
          <MenuItem value="scrape">スクレイプ</MenuItem>
          <MenuItem value="web_search">Web検索</MenuItem>
          <MenuItem value="llm_extract">LLM抽出（安価・鮮度注意）</MenuItem>
          <MenuItem value="manual">手入力</MenuItem>
          <MenuItem value="llm_web_search">旧LLM知識（非推奨）</MenuItem>
        </TextField>
        <TextField label="出典URL" value={sourceUrl} onChange={(e) => setField('sourceUrl', e.target.value)} />
        {isPlatform && (
          <>
            <TextField select label="ステータス" value={dataStatus} onChange={(e) => setField('dataStatus', e.target.value)}>
              <MenuItem value="draft">下書き</MenuItem>
              <MenuItem value="published">公開</MenuItem>
            </TextField>
            <TextField
              select
              label="暫定データ"
              value={isProvisional ? 'yes' : 'no'}
              onChange={(e) => setField('isProvisional', e.target.value === 'yes')}
            >
              <MenuItem value="yes">暫定</MenuItem>
              <MenuItem value="no">確定</MenuItem>
            </TextField>
          </>
        )}

        {isPlatform ? (
          <Button variant="outlined" onClick={handleSave} disabled={!name.trim() || Boolean(loadError)}>
            手入力のみ保存（メタデータ更新なし）
          </Button>
        ) : (
          <Alert severity="info">
            企業情報は全校で共有するため、手入力での保存はシステム管理者のみ行えます。修正が必要なときはシステム管理者に依頼してください。
          </Alert>
        )}
      </Stack>
      )}
      {isPlatform ? (
        <CompanyUsersPanel companyId={id} />
      ) : (
        <Alert severity="info">
          企業ユーザーの招待・無効化は全校共有の操作のため、システム管理者のみ行えます。
        </Alert>
      )}
    </AdminFormContainer>
  )
}
