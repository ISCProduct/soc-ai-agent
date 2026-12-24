'use client'

import { useState } from 'react'
import {
  Alert,
  Button,
  Paper,
  TableBody,
  TableCell,
  TableHead,
  TablePagination,
  TableRow,
} from '@mui/material'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { EmptyState } from '@/components/common/EmptyState'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { useStudentTendencies } from './useStudentTendencies'
import { FilterIndicator } from './components/FilterIndicator'
import { StudentFilters } from './components/StudentFilters'
import { StudentInsightRow, STUDENT_COLUMNS } from './components/StudentInsightRow'

// 取得・絞り込み・案内の送信は useStudentTendencies、絞り込みの欄と生徒の行は components/ に分けている（SOCAIAGENT-552）
export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent adminEmail={user.email} /> : null
}

function AuthorizedPageContent({ adminEmail }: { adminEmail: string }) {
  const t = useStudentTendencies(adminEmail)
  const [expanded, setExpanded] = useState<number | null>(null)
  // 未活動の判定は描画のたびに同じ基準時刻で行う
  const [now] = useState(() => new Date())

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.wide}>
      <AdminPageHeader
        title="生徒の傾向分析"
        description="担当する生徒のスコア傾向を、タイプと向いている業界で一覧比較します。"
        backHref="/admin"
      />

      {/* 教育現場での誤用を防ぐため、断定的な評価ではないことを明示する */}
      <Alert severity="info" sx={{ mb: 2 }}>
        ここに表示されるタイプや業界は、これまでのスコアから算出した<strong>あくまで参考情報</strong>です。
        生徒の適性や進路を断定するものではありません。面談のきっかけとしてご活用ください。
      </Alert>

      <ErrorAlert error={t.loadError} />
      <ErrorAlert error={t.error} onClose={() => t.setError('')} />

      <StudentFilters
        query={t.query}
        onQueryChange={(value) => { t.setQuery(value); t.setPage(0) }}
        schoolId={t.schoolId}
        onSchoolChange={(id) => { t.setSchoolId(id); t.setPage(0) }}
        onSchoolResolved={t.onSchoolResolved}
        inactiveOnly={t.inactiveOnly}
        onInactiveOnlyChange={(checked) => { t.setInactiveOnly(checked); t.setPage(0) }}
        lowMatchOnly={t.lowMatchOnly}
        onLowMatchOnlyChange={(checked) => { t.setLowMatchOnly(checked); t.setPage(0) }}
        resumeNeedsAttentionOnly={t.resumeNeedsAttentionOnly}
        onResumeNeedsAttentionOnlyChange={(checked) => { t.setResumeNeedsAttentionOnly(checked); t.setPage(0) }}
      />

      <FilterIndicator
        conditions={t.conditions}
        total={t.total}
        overallTotal={t.overallTotal}
        loading={t.loading}
        failed={Boolean(t.loadError)}
        hasNoData={t.students.some((s) => !s.data_available)}
        onClear={t.clearFilters}
      />

      <Paper elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        <AdminTableWrapper>
          <TableHead>
            <TableRow sx={{ bgcolor: 'action.hover' }}>
              <TableCell>氏名</TableCell>
              <TableCell>最終活動</TableCell>
              <TableCell>タイプ</TableCell>
              <TableCell>気になる点</TableCell>
              <TableCell>学生への案内</TableCell>
              <TableCell>詳細</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {t.loading ? (
              <TableSkeletonRows rows={5} columns={STUDENT_COLUMNS} label="生徒の一覧を読み込み中" />
            ) : t.students.length === 0 ? (
              <TableRow>
                <TableCell colSpan={STUDENT_COLUMNS}>
                  {t.loadError || t.error ? null : t.filtered ? (
                    <EmptyState
                      title="条件に合う生徒はいません"
                      description="絞り込みを外すと、担当の生徒全員を表示します。"
                      action={<Button variant="outlined" onClick={t.clearFilters}>絞り込みを外す</Button>}
                    />
                  ) : (
                    <EmptyState
                      title="担当の生徒がまだいません"
                      description="生徒が学校のアカウントで登録すると、ここに並びます。"
                    />
                  )}
                </TableCell>
              </TableRow>
            ) : t.students.map((s) => (
              <StudentInsightRow
                key={s.user_id}
                student={s}
                now={now}
                schoolId={t.schoolId}
                open={expanded === s.user_id}
                onToggle={() => setExpanded(expanded === s.user_id ? null : s.user_id)}
                sendingKeys={t.sendingKeys}
                sentKeys={t.sentKeys}
                onSendGuidance={t.sendGuidance}
              />
            ))}
          </TableBody>
        </AdminTableWrapper>
        <TablePagination
          component="div"
          count={t.total}
          page={t.page}
          onPageChange={(_, p) => t.setPage(p)}
          rowsPerPage={t.rowsPerPage}
          onRowsPerPageChange={(e) => { t.setRowsPerPage(Number(e.target.value)); t.setPage(0) }}
          rowsPerPageOptions={[10, 25, 50]}
          labelRowsPerPage="表示件数:"
          labelDisplayedRows={({ from, to, count }) => `${from}–${to} / ${count}`}
        />
      </Paper>
    </PageContainer>
  )
}
