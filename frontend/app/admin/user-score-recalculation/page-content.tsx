'use client'

import { useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Paper,
  Stack,
  Typography,
} from '@mui/material'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { PageLoading } from '@/components/common/PageLoading'
import { JobList } from './components/JobList'
import { RunConfirmDialog } from './components/RunConfirmDialog'
import { useRecalculationJobs } from './hooks/useRecalculationJobs'

export default function PageContent() {
  const platformReady = useRequirePlatformAdmin()
  const {
    preview, job, loading, processing, rollbackMessage, dryRunText, dryRunning, error,
    loadData, startJob, pauseJob, resumeJob, continueJob, cancelJob, runDryRun, rollbackJob,
  } = useRecalculationJobs()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [cancelConfirmOpen, setCancelConfirmOpen] = useState(false)
  const [rollbackConfirmOpen, setRollbackConfirmOpen] = useState(false)

  if (!platformReady) return null

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title="ユーザースコア再計算"
        description="旧計算版のチャットスコアを、保存済みの質問・回答から再構築します。"
        backHref="/admin"
      />
      {error && (
        <Alert
          severity="error"
          sx={{ mb: 2 }}
          action={<Button color="inherit" size="small" onClick={() => void loadData()}>再読み込み</Button>}
        >
          {error}
        </Alert>
      )}
      {loading ? (
        <PageLoading message="再計算の情報を読み込み中" fullScreen={false} showBrand={false} />
      ) : (
        <Stack spacing={2}>
          {preview && (
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Typography variant="h6" gutterBottom>実行前の見積もり</Typography>
              <Typography>計算版: {preview.calculation_version}</Typography>
              <Typography>再計算可能なセッション: {preview.eligible_sessions} 件</Typography>
              <Typography>対象外の古いセッション: {preview.unsupported_sessions} 件</Typography>
              <Typography>LLM呼び出し上限見積もり: {preview.estimated_llm_calls} 回</Typography>
              <Typography>費用概算: ${preview.estimated_cost_usd.toFixed(4)} USD</Typography>
              {preview.eligible_sessions === 0 && (
                <Alert severity="info" sx={{ mt: 2 }}>
                  再計算が必要な対象はありません。
                </Alert>
              )}
              <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
                {preview.cost_estimate_note}
              </Typography>
              {preview.unsupported_sessions > 0 && (
                <Alert severity="warning" sx={{ mt: 2 }}>
                  面接・書類評価が混在するセッションや元データがないスコアは、誤上書きを避けるため対象外です。
                </Alert>
              )}
              <Button
                variant="contained"
                sx={{ mt: 2 }}
                disabled={preview.eligible_sessions === 0 || job?.status === 'running' || job?.status === 'paused' || processing}
                onClick={() => setConfirmOpen(true)}
              >
                再計算を開始
              </Button>
              <Button
                variant="outlined"
                sx={{ mt: 2, ml: 1 }}
                disabled={preview.eligible_sessions === 0 || dryRunning || processing}
                onClick={() => void runDryRun()}
              >
                {dryRunning ? '確認中…' : '再計算後の値を確認'}
              </Button>
              <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
                先頭の3セッションだけを再計算して、保存せずに現在の値と比べます。LLM を呼ぶので費用がかかります。
              </Typography>
              {dryRunText && (
                <Typography
                  component="pre"
                  variant="body2"
                  sx={{ mt: 1, p: 1, overflowX: 'auto', bgcolor: 'action.hover', fontFamily: 'monospace' }}
                >
                  {dryRunText}
                </Typography>
              )}
            </Paper>
          )}
          {job && (
            <JobList
              job={job}
              processing={processing}
              rollbackMessage={rollbackMessage}
              onContinue={continueJob}
              onPause={pauseJob}
              onResume={resumeJob}
              onCancel={() => setCancelConfirmOpen(true)}
              onRollback={() => setRollbackConfirmOpen(true)}
            />
          )}
        </Stack>
      )}
      <RunConfirmDialog
        open={confirmOpen}
        preview={preview}
        onClose={() => setConfirmOpen(false)}
        onConfirm={() => {
          setConfirmOpen(false)
          void startJob()
        }}
      />
      <Dialog
        open={cancelConfirmOpen}
        onClose={() => setCancelConfirmOpen(false)}
        aria-labelledby="user-score-cancel-title"
        aria-describedby="user-score-cancel-description"
      >
        <DialogTitle id="user-score-cancel-title">再計算を中止しますか？</DialogTitle>
        <DialogContent>
          <Typography id="user-score-cancel-description">
            再計算済みのセッションは新しい値のまま残ります（中止の後に「元に戻す」で戻せます）。未処理のセッションは、次に開始するジョブの対象になります。
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCancelConfirmOpen(false)}>戻る</Button>
          <Button
            variant="contained"
            color="error"
            onClick={() => {
              setCancelConfirmOpen(false)
              void cancelJob()
            }}
          >
            中止する
          </Button>
        </DialogActions>
      </Dialog>
      <Dialog
        open={rollbackConfirmOpen}
        onClose={() => setRollbackConfirmOpen(false)}
        aria-labelledby="user-score-rollback-title"
        aria-describedby="user-score-rollback-description"
      >
        <DialogTitle id="user-score-rollback-title">再計算の前の値に戻しますか？</DialogTitle>
        <DialogContent>
          <Typography id="user-score-rollback-description">
            このジョブが置き換えたスコアを元に戻し、企業マッチングも作り直します。再計算の後にチャット回答や履歴書・ES・面接の反映があったセッションは戻しません。
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRollbackConfirmOpen(false)}>戻る</Button>
          <Button
            variant="contained"
            color="error"
            onClick={() => {
              setRollbackConfirmOpen(false)
              void rollbackJob()
            }}
          >
            元に戻す
          </Button>
        </DialogActions>
      </Dialog>
    </PageContainer>
  )
}
