'use client'

import { useEffect, useState } from 'react'
import { useParams } from 'next/navigation'
import { Alert, Box, Button, CircularProgress, Paper, Stack, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { AdminFormContainer } from '@/components/admin/AdminFormContainer'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useInterviewQuestions } from './useInterviewQuestions'
import { QuestionTable } from './components/QuestionTable'
import { QuestionFormDialog } from './components/QuestionFormDialog'
import { GeneratedQuestionsDialog } from './components/GeneratedQuestionsDialog'
import { DeleteQuestionDialog } from './components/DeleteQuestionDialog'

// 取得・保存・AI 生成は useInterviewQuestions、表とダイアログは components/ に分けている（SOCAIAGENT-552）
export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const params = useParams()
  const id = params.id as string

  // 企業マスタ・面接質問は全校共有のため、書き込みはシステム管理者のみ（API も 403 を返す）
  const [isPlatform, setIsPlatform] = useState(false)
  useEffect(() => {
    getAdminSchoolAccess()
      .then((access) => setIsPlatform(!access.restricted))
      .catch(() => setIsPlatform(false))
  }, [])

  const q = useInterviewQuestions(id)

  return (
    <AdminFormContainer
      title={`面接質問管理: ${q.companyName}`}
      maxWidth={960}
      backHref="/admin/companies"
      backLabel="企業一覧に戻る"
    >
      <ErrorAlert error={q.error} />
      {q.success && (
        <Alert severity="success" sx={{ mb: 2 }} onClose={() => q.setSuccess('')}>
          {q.success}
        </Alert>
      )}

      <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', mb: 2 }}>
        <Typography variant="body2" color="text.secondary">
          登録した質問はAI面接のシステムプロンプトに自動的に注入されます。
        </Typography>
        {isPlatform && (
          <Stack direction="row" spacing={1}>
            <Button
              variant="outlined"
              startIcon={q.generating ? <CircularProgress size={16} /> : <AutoAwesomeIcon />}
              onClick={q.handleGenerate}
              disabled={q.generating}
            >
              {q.generating ? 'AI生成中...' : 'AIで自動生成'}
            </Button>
            <Button variant="contained" startIcon={<AddIcon />} onClick={q.openCreate}>
              質問を追加
            </Button>
          </Stack>
        )}
      </Box>
      {!isPlatform && (
        <Alert severity="info" sx={{ mb: 2 }}>
          面接質問は全校で共有するため、追加・編集・削除はシステム管理者のみ行えます。修正が必要なときはシステム管理者に依頼してください。
        </Alert>
      )}

      {q.loading ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : q.questions.length === 0 ? (
        <Paper elevation={0} sx={{ p: 4, textAlign: 'center', border: '1px dashed #e2e8f0' }}>
          <Typography color="text.secondary">{isPlatform ? '質問が登録されていません。「質問を追加」から登録してください。' : '質問が登録されていません。'}</Typography>
        </Paper>
      ) : (
        <QuestionTable questions={q.questions} isPlatform={isPlatform} onEdit={q.openEdit} onDelete={q.openDelete} />
      )}

      {/* 作成/編集ダイアログ */}
      <QuestionFormDialog
        open={q.dialogOpen}
        editing={q.editingId !== null}
        form={q.form}
        setForm={q.setForm}
        saving={q.saving}
        onClose={() => q.setDialogOpen(false)}
        onSave={q.handleSave}
      />

      {/* AI生成プレビューダイアログ */}
      <GeneratedQuestionsDialog
        open={q.generateDialogOpen}
        questions={q.generatedQuestions}
        selectedIndices={q.selectedIndices}
        onToggle={q.toggleSelectIndex}
        adding={q.addingGenerated}
        onClose={() => q.setGenerateDialogOpen(false)}
        onAdd={q.handleAddGenerated}
      />

      {/* 削除確認ダイアログ */}
      <DeleteQuestionDialog
        open={q.deleteConfirmId !== null}
        error={q.deleteError}
        deleting={q.deleting}
        onClose={() => q.setDeleteConfirmId(null)}
        onConfirm={q.handleDelete}
      />
    </AdminFormContainer>
  )
}
