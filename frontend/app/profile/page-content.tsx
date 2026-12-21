'use client'

import { Suspense, useEffect, useState } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  Box,
  Button,
  Card,
  CardContent,
  Container,
  Typography,
  Snackbar,
} from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import { authService, User } from '@/lib/auth'
import GitHubSkills from '@/components/github-skills'
import { GrowthHistoryCard } from '@/components/profile/GrowthHistoryCard'
import { ScoutPreferencesCard } from '@/components/profile/ScoutPreferencesCard'
import { TrainingConsentCard } from '@/components/profile/TrainingConsentCard'
import { TechnologySkillsCard } from '@/components/profile/TechnologySkillsCard'
import { DeleteAccountDialog } from '@/components/profile/DeleteAccountDialog'
import { ABOVE_BOTTOM_NAV_SX, SNACKBAR_AUTO_HIDE_MS } from '@/lib/sidebar-nav'
import { PageLoading } from '@/components/common/PageLoading'
import { StudentThemeToggle } from '@/components/layout/StudentThemeToggle'
import { useProfileForm } from './useProfileForm'
import { useGoogleCalendar } from './useGoogleCalendar'
import { useDeleteAccount } from './useDeleteAccount'
import { ProfileSummaryCard } from './components/ProfileSummaryCard'
import { ProfileEditForm } from './components/ProfileEditForm'
import { GoogleCalendarCard } from './components/GoogleCalendarCard'
import { NotificationSettingsCard } from './components/NotificationSettingsCard'
import { AccountSection } from './components/AccountSection'

// 編集フォーム・Google カレンダー連携・退会は、フック（use*.ts）と components/ に分けている（SOCAIAGENT-539）。

export default function PageContent() {
  return (
    <Suspense fallback={<PageLoading message="プロフィールを読み込んでいます..." />}>
      <ProfilePageContent />
    </Suspense>
  )
}

function ProfilePageContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const [user, setUser] = useState<User | null>(null)
  const [authLoading, setAuthLoading] = useState(true)
  const form = useProfileForm()
  const calendar = useGoogleCalendar()
  const deleteAccount = useDeleteAccount()
  const { loadFrom } = form
  const { fetchStatus, applyCallbackParams } = calendar

  useEffect(() => {
    const storedUser = authService.getStoredUser()
    if (!storedUser) {
      router.replace('/login')
      return
    }
    setUser(storedUser)
    loadFrom(storedUser)
    fetchStatus()
    setAuthLoading(false)
  }, [router, loadFrom, fetchStatus])

  // クエリの掃除は別の effect にする。同じ effect に入れると searchParams の変化で
  // フォームの初期化とカレンダー状態の取得がもう一度走り、入力途中の値を上書きする。
  useEffect(() => {
    applyCallbackParams(searchParams)
    if (searchParams.get('calendar_connected') === '1' || searchParams.get('calendar_error')) {
      router.replace('/profile')
    }
  }, [router, searchParams, applyCallbackParams])

  const handleSubmit = () => {
    if (!user) return
    const wasFirstTime = form.isFirstTime
    form.submit(user, (updated) => {
      setUser(updated)
      if (wasFirstTime) {
        router.replace('/')
      }
    })
  }

  if (authLoading || !user) {
    return <PageLoading message="プロフィールを読み込んでいます..." />
  }

  const isGuest = user.is_guest === true

  return (
    <Box sx={{ minHeight: 'var(--student-content-height, 100dvh)', bgcolor: 'background.default' }}>
      {/* ページヘッダー */}
      <Box sx={{ bgcolor: 'white', borderBottom: '1px solid #e0e0e0', py: 1.5 }}>
        <Container maxWidth="lg">
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <Typography variant="h6" component="h1" fontWeight="bold" color="primary">
              プロフィール
            </Typography>
            <Button
              startIcon={<ArrowBackIcon />}
              onClick={() => router.push('/')}
              size="small"
            >
              ホームへ戻る
            </Button>
          </Box>
        </Container>
      </Box>

      <Container maxWidth="lg" sx={{ py: 4, pb: { xs: 12, md: 4 } }}>
        <Card sx={{ mb: 3, borderRadius: 2 }}>
          <CardContent sx={{ p: 3 }}>
            <StudentThemeToggle />
          </CardContent>
        </Card>
        {/* 自己分析ポートフォリオ（#2030）。診断・面接・ES・適性検査をまとめて PDF にできる */}
        {!isGuest && (
          <Card sx={{ mb: 3, borderRadius: 2 }}>
            <CardContent sx={{ p: 3, display: 'flex', alignItems: { sm: 'center' }, justifyContent: 'space-between', gap: 2, flexDirection: { xs: 'column', sm: 'row' } }}>
              <Box>
                <Typography variant="subtitle1" component="h2" fontWeight="bold">自己分析ポートフォリオ</Typography>
                <Typography variant="body2" color="text.secondary">
                  診断・面接・ES 添削・適性検査の結果を1つにまとめ、PDF で保存できます
                </Typography>
              </Box>
              <Button variant="outlined" onClick={() => router.push('/portfolio')} sx={{ flexShrink: 0 }}>
                ポートフォリオを作る
              </Button>
            </CardContent>
          </Card>
        )}
        <GrowthHistoryCard />
        <ProfileSummaryCard
          user={user}
          name={form.values.name}
          targetLevel={form.values.targetLevel}
          schoolName={form.values.schoolName}
          displaySchoolName={form.displaySchoolName}
        />

        {/* メインコンテンツ */}
        <Box sx={{ display: 'flex', gap: 3, alignItems: 'flex-start', flexWrap: { xs: 'wrap', md: 'nowrap' } }}>
          {/* 左カラム: プロフィール編集フォーム */}
          <Box sx={{ width: { xs: '100%', md: 420 }, flexShrink: 0 }}>
            <ProfileEditForm form={form} onSubmit={handleSubmit} />
          </Box>

          {/* 右カラム: GitHub スキル分析（ゲストアカウントは非表示） */}
          {!isGuest && (
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <GitHubSkills userId={user.user_id} targetRole={user.target_level} />
            </Box>
          )}
        </Box>
      </Container>

      {/* 技術の3段階自己評価（SOCAIAGENT-920）。ゲストアカウントは非表示 */}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <TechnologySkillsCard />
        </Container>
      )}

      {/* スカウト設定（希望条件・企業への公開同意）#1094。ゲストアカウントは非表示 */}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <ScoutPreferencesCard />
        </Container>
      )}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <TrainingConsentCard />
        </Container>
      )}

      {/* 予定の通知の設定（SOCAIAGENT-603） */}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <NotificationSettingsCard />
        </Container>
      )}

      {/* Googleカレンダー連携セクション */}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <GoogleCalendarCard calendar={calendar} />
        </Container>
      )}

      {/* アカウント管理セクション */}
      <AccountSection isGuest={isGuest} onDeleteClick={deleteAccount.openDialog} />

      {/* アカウント削除確認ダイアログ */}
      <DeleteAccountDialog
        open={deleteAccount.open}
        deleting={deleteAccount.deleting}
        error={deleteAccount.error}
        onDismissError={deleteAccount.dismissError}
        onClose={deleteAccount.close}
        onConfirm={deleteAccount.confirm}
      />

      {/* 保存成功トースト */}
      <Snackbar
        open={form.saved}
        autoHideDuration={SNACKBAR_AUTO_HIDE_MS}
        onClose={form.closeSaved}
        message="プロフィールを保存しました"
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
        // 下部ナビの上へ逃がす（#2222）
        sx={ABOVE_BOTTOM_NAV_SX}
      />
    </Box>
  )
}
