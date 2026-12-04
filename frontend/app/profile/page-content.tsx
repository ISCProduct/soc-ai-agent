'use client'

import { Suspense, useEffect, useState } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  Avatar,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Container,
  Divider,
  MenuItem,
  TextField,
  Typography,
  Snackbar,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import PersonIcon from '@mui/icons-material/Person'
import SchoolIcon from '@mui/icons-material/School'
import WorkIcon from '@mui/icons-material/Work'
import EmojiEventsIcon from '@mui/icons-material/EmojiEvents'
import SaveIcon from '@mui/icons-material/Save'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import { authService, User } from '@/lib/auth'
import { CERTIFICATION_OPTIONS, joinCertifications, splitCertifications } from '@/lib/profile'
import GitHubSkills from '@/components/github-skills'
import { GrowthHistoryCard } from '@/components/profile/GrowthHistoryCard'
import { ScoutPreferencesCard } from '@/components/profile/ScoutPreferencesCard'
import { TrainingConsentCard } from '@/components/profile/TrainingConsentCard'
import { DeleteAccountDialog } from '@/components/profile/DeleteAccountDialog'
import { ABOVE_BOTTOM_NAV_SX, SNACKBAR_AUTO_HIDE_MS } from '@/lib/sidebar-nav'
import { PageLoading } from '@/components/common/PageLoading'
import { StudentThemeToggle } from '@/components/layout/StudentThemeToggle'
import { isGoogleAuthUrl } from '@/lib/google-auth-url'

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
  const [name, setName] = useState('')
  const [targetLevel, setTargetLevel] = useState('新卒')
  const [schoolName, setSchoolName] = useState('')
  const [schoolOption, setSchoolOption] = useState('other')
  const [certificationsAcquired, setCertificationsAcquired] = useState<string[]>([])
  const [certificationsInProgress, setCertificationsInProgress] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [saved, setSaved] = useState(false)
  const [isFirstTime, setIsFirstTime] = useState(false)
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [calendarConnected, setCalendarConnected] = useState(false)
  const [calendarLoading, setCalendarLoading] = useState(false)
  const [calendarMessage, setCalendarMessage] = useState('')
  const [calendarStatusError, setCalendarStatusError] = useState(false)
  const [calendarStatusLoading, setCalendarStatusLoading] = useState(true)

  const fetchCalendarStatus = async () => {
    setCalendarStatusLoading(true)
    setCalendarStatusError(false)
    try {
      const r = await fetch('/api/google-calendar/status', {
        headers: authService.getUserFetchHeaders(),
      })
      if (r.status === 401) {
        // 未ログイン・セッション切れ時は連携状態を取得しない（エラー表示はしない）
        return
      }
      if (!r.ok) {
        setCalendarStatusError(true)
        return
      }
      const d = await r.json()
      setCalendarConnected(d.connected === true)
    } catch {
      // 通信障害時は「未連携」と誤表示せず、エラー状態を示す
      setCalendarStatusError(true)
    } finally {
      setCalendarStatusLoading(false)
    }
  }

  useEffect(() => {
    const storedUser = authService.getStoredUser()
    if (!storedUser) {
      router.replace('/login')
      return
    }
    setUser(storedUser)
    setName(storedUser.name || '')

    const storedSchool = storedUser.school_name || ''
    const predefinedSchools = ['学校法人岩崎学園情報科学専門学校', '横浜デジタルアーツ専門学校']
    if (predefinedSchools.includes(storedSchool)) {
      setSchoolOption(storedSchool)
      setSchoolName(storedSchool)
    } else {
      setSchoolOption('other')
      setSchoolName(storedSchool)
    }

    setCertificationsAcquired(splitCertifications(storedUser.certifications_acquired))
    setCertificationsInProgress(storedUser.certifications_in_progress || '')

    if (storedUser.target_level === '新卒' || storedUser.target_level === '中途') {
      setTargetLevel(storedUser.target_level)
    }

    // 初回セットアップかどうか（target_levelが未設定なら初回）
    const firstTime = !storedUser.target_level || (storedUser.target_level !== '新卒' && storedUser.target_level !== '中途')
    setIsFirstTime(firstTime)

    // Googleカレンダー連携状態を取得
    fetchCalendarStatus()

    // コールバック後のメッセージ処理
    const calendarConnectedParam = searchParams.get('calendar_connected')
    const calendarErrorParam = searchParams.get('calendar_error')
    if (calendarConnectedParam === '1') {
      setCalendarConnected(true)
      setCalendarMessage('Googleカレンダーと連携しました')
    } else if (calendarErrorParam) {
      setCalendarMessage('Googleカレンダーの連携に失敗しました')
    }
    // メッセージを出したら URL から外す。残すと再読込・戻るのたびに同じメッセージが出る。
    // 外すと searchParams が変わってこの effect がもう一度走るが、分岐に入らないので
    // メッセージの state（calendarMessage）はそのまま残る。
    if (calendarConnectedParam === '1' || calendarErrorParam) {
      router.replace('/profile')
    }

    setAuthLoading(false)
  }, [router, searchParams])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!user) return

    // required は空文字しか止めない。空白だけの名前・学校名は保存させない
    const trimmedName = name.trim()
    const finalSchoolName = (schoolOption === 'other' ? schoolName : schoolOption).trim()
    if (!trimmedName) {
      setError('名前を入力してください')
      return
    }
    if (!finalSchoolName) {
      setError('学校名を入力してください')
      return
    }

    setError('')
    setLoading(true)
    try {
      const response = await authService.updateProfile(
        user.user_id,
        trimmedName,
        targetLevel,
        finalSchoolName,
        joinCertifications(certificationsAcquired),
        certificationsInProgress,
      )
      await authService.saveAuth(response)
      setUser(authService.getStoredUser())
      setSaved(true)
      if (isFirstTime) {
        router.replace('/')
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : '保存に失敗しました')
    } finally {
      setLoading(false)
    }
  }

  const handleDeleteAccount = async () => {
    if (!user) return
    setDeleting(true)
    setDeleteError('')
    try {
      const res = await fetch('/api/auth/account', {
        method: 'DELETE',
        headers: authService.getUserFetchHeaders(),
      })
      if (!res.ok) {
        // 応答本文はサーバー内部の文言を含みうるので出さない
        setDeleteError('退会できませんでした。時間をおいてもう一度お試しください')
        return
      }
      authService.logout?.()
      router.replace('/login?deleted=1')
    } catch {
      setDeleteError('退会できませんでした。通信を確かめてもう一度お試しください')
    } finally {
      setDeleting(false)
    }
  }

  const handleCalendarConnect = async () => {
    if (!user) return
    try {
      // Next.jsプロキシ経由で認証URLを取得し、ブラウザをリダイレクトする
      const res = await fetch('/api/google-calendar/connect', {
        headers: authService.getUserFetchHeaders(),
      })
      if (!res.ok) throw new Error('Failed to get auth URL')
      const data = await res.json()
      if (!isGoogleAuthUrl(data.auth_url)) throw new Error('Unexpected auth URL')
      window.location.href = data.auth_url
    } catch {
      setCalendarMessage('Googleカレンダー連携の開始に失敗しました')
    }
  }

  const handleCalendarDisconnect = async () => {
    setCalendarLoading(true)
    setCalendarMessage('')
    try {
      const res = await fetch('/api/google-calendar/disconnect', {
        method: 'DELETE',
        headers: authService.getUserFetchHeaders(),
      })
      if (res.ok) {
        setCalendarConnected(false)
        setCalendarMessage('Googleカレンダーの連携を解除しました')
      } else {
        setCalendarMessage('連携解除に失敗しました')
      }
    } catch {
      setCalendarMessage('通信できませんでした。接続を確かめてもう一度お試しください')
    } finally {
      setCalendarLoading(false)
    }
  }

  if (authLoading || !user) {
    return <PageLoading message="プロフィールを読み込んでいます..." />
  }

  const avatarLetter = name.trim() ? name.trim()[0].toUpperCase() : user.email[0].toUpperCase()
  const isGitHubUser = user.oauth_provider === 'github'
  const isGuest = user.is_guest === true

  return (
    <Box sx={{ minHeight: '100vh', bgcolor: 'background.default' }}>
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
        {/* ユーザーヘッダーカード */}
        <Card sx={{ mb: 3, borderRadius: 2 }}>
          <CardContent sx={{ p: 3 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 2.5, flexWrap: 'wrap' }}>
              <Avatar
                src={user.avatar_url || undefined}
                sx={{ width: 72, height: 72, fontSize: '1.8rem', bgcolor: 'primary.main' }}
              >
                {!user.avatar_url && avatarLetter}
              </Avatar>
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', mb: 0.5 }}>
                  <Typography variant="h5" fontWeight="bold" noWrap>
                    {name || '（名前未設定）'}
                  </Typography>
                  {isGitHubUser && (
                    <Chip
                      label="GitHub連携済み"
                      size="small"
                      sx={{ bgcolor: '#24292e', color: 'white', fontSize: '0.7rem' }}
                    />
                  )}
                  {(targetLevel === '新卒' || targetLevel === '中途') && (
                    <Chip
                      label={targetLevel}
                      size="small"
                      color="primary"
                      variant="outlined"
                    />
                  )}
                </Box>
                <Typography variant="body2" color="text.secondary">
                  {user.email}
                </Typography>
                {schoolName && (
                  <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25 }}>
                    {schoolOption === 'other' ? schoolName : schoolOption}
                  </Typography>
                )}
              </Box>
            </Box>
          </CardContent>
        </Card>

        {/* メインコンテンツ */}
        <Box sx={{ display: 'flex', gap: 3, alignItems: 'flex-start', flexWrap: { xs: 'wrap', md: 'nowrap' } }}>
          {/* 左カラム: プロフィール編集フォーム */}
          <Box sx={{ width: { xs: '100%', md: 420 }, flexShrink: 0 }}>
            <Card sx={{ borderRadius: 2, height: '100%' }}>
              <CardContent sx={{ p: 3 }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 3 }}>
                  <PersonIcon color="primary" />
                  <Typography variant="h6" fontWeight="bold">
                    {isFirstTime ? 'はじめに情報を入力してください' : 'プロフィール編集'}
                  </Typography>
                </Box>

                {isFirstTime && (
                  <Alert severity="info" sx={{ mb: 2 }}>
                    診断の質問内容を最適化するために必要です。
                  </Alert>
                )}

                {error && (
                  <Alert severity="error" sx={{ mb: 2 }}>
                    {error}
                  </Alert>
                )}

                <Box component="form" onSubmit={handleSubmit}>
                  {/* 基本情報 */}
                  <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
                    <PersonIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
                    <Typography variant="body2" fontWeight="bold" color="text.secondary">
                      基本情報
                    </Typography>
                  </Box>
                  {/* 入力欄は size="small"（高さ約40px）にしない。押せる範囲を 44px 以上にする（#2214） */}
                  <TextField
                    fullWidth
                    label="名前"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                    sx={{ mb: 2 }}
                  />
                  <TextField
                    fullWidth
                    select
                    label="区分"
                    value={targetLevel}
                    onChange={(e) => setTargetLevel(e.target.value)}
                    sx={{ mb: 3 }}
                  >
                    <MenuItem value="新卒">新卒</MenuItem>
                    <MenuItem value="中途">中途</MenuItem>
                  </TextField>

                  <Divider sx={{ mb: 2 }} />

                  {/* 学校情報 */}
                  <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
                    <SchoolIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
                    <Typography variant="body2" fontWeight="bold" color="text.secondary">
                      学校
                    </Typography>
                  </Box>
                  <TextField
                    fullWidth
                    select
                    label="学校名"
                    value={schoolOption}
                    onChange={(e) => setSchoolOption(e.target.value)}
                    required
                    sx={{ mb: 2 }}
                  >
                    <MenuItem value="学校法人岩崎学園情報科学専門学校">
                      学校法人岩崎学園情報科学専門学校
                    </MenuItem>
                    <MenuItem value="横浜デジタルアーツ専門学校">
                      横浜デジタルアーツ専門学校
                    </MenuItem>
                    <MenuItem value="other">その他</MenuItem>
                  </TextField>
                  {schoolOption === 'other' && (
                    <TextField
                      fullWidth
                      label="学校名（その他）"
                      value={schoolName}
                      onChange={(e) => setSchoolName(e.target.value)}
                      required
                      sx={{ mb: 2 }}
                    />
                  )}

                  <Divider sx={{ mb: 2 }} />

                  {/* 資格 */}
                  <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
                    <EmojiEventsIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
                    <Typography variant="body2" fontWeight="bold" color="text.secondary">
                      資格
                    </Typography>
                  </Box>
                  <TextField
                    fullWidth
                    select
                    label="取得資格"
                    value={certificationsAcquired}
                    onChange={(e) =>
                      setCertificationsAcquired(
                        typeof e.target.value === 'string' ? e.target.value.split(',') : (e.target.value as string[]),
                      )
                    }
                    SelectProps={{
                      multiple: true,
                      renderValue: (selected) => (selected as string[]).join(', '),
                    }}
                    helperText="複数選択可"
                    sx={{ mb: 2 }}
                  >
                    {CERTIFICATION_OPTIONS.map((option) => (
                      <MenuItem key={option} value={option}>
                        {option}
                      </MenuItem>
                    ))}
                  </TextField>
                  <TextField
                    fullWidth
                    label="勉強中の資格"
                    value={certificationsInProgress}
                    onChange={(e) => setCertificationsInProgress(e.target.value)}
                    placeholder="例: 応用情報技術者、AWS SAA（改行区切り可）"
                    multiline
                    minRows={2}
                    sx={{ mb: 3 }}
                  />

                  <Button
                    type="submit"
                    fullWidth
                    variant="contained"
                    size="large"
                    disabled={loading}
                    startIcon={<SaveIcon />}
                  >
                    {loading ? '保存中...' : isFirstTime ? '登録して診断を始める' : '保存する'}
                  </Button>
                </Box>
              </CardContent>
            </Card>
          </Box>

          {/* 右カラム: GitHub スキル分析（ゲストアカウントは非表示） */}
          {!isGuest && (
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <GitHubSkills userId={user.user_id} targetRole={user.target_level} />
            </Box>
          )}
        </Box>
      </Container>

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

      {/* Googleカレンダー連携セクション */}
      {!isGuest && (
        <Container maxWidth="lg" sx={{ mb: 4 }}>
          <Card sx={{ borderRadius: 2 }}>
            <CardContent sx={{ p: 3 }}>
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
                <WorkIcon color="primary" />
                <Typography variant="h6" fontWeight="bold">
                  Googleカレンダー連携
                </Typography>
                {calendarConnected && (
                  <Chip label="連携済み" size="small" color="success" />
                )}
              </Box>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
                連携することで、面接スケジュールを登録・変更・キャンセルした際にGoogleカレンダーへ自動同期されます。
              </Typography>
              {calendarMessage && (
                <Alert role="alert"
                  severity={calendarConnected && calendarMessage.includes('連携しました') ? 'success' : calendarMessage.includes('解除') ? 'info' : 'error'}
                  sx={{ mb: 2 }}
                >
                  {calendarMessage}
                </Alert>
              )}
              {calendarStatusError ? (
                <Alert role="alert"
                  severity="warning"
                  sx={{ mb: 2 }}
                  action={
                    <Button color="inherit" size="small" onClick={fetchCalendarStatus} disabled={calendarStatusLoading}>
                      {calendarStatusLoading ? '再試行中...' : '再試行'}
                    </Button>
                  }
                >
                  連携状態を確認できませんでした。通信状況をご確認のうえ、再試行してください。
                </Alert>
              ) : calendarConnected ? (
                <Button
                  variant="outlined"
                  color="error"
                  size="small"
                  onClick={handleCalendarDisconnect}
                  disabled={calendarLoading}
                >
                  {calendarLoading ? '解除中...' : '連携を解除する'}
                </Button>
              ) : (
                <Button
                  variant="contained"
                  size="small"
                  onClick={handleCalendarConnect}
                  sx={{ bgcolor: '#4285F4', '&:hover': { bgcolor: '#3367D6' } }}
                >
                  Googleカレンダーと連携する
                </Button>
              )}
            </CardContent>
          </Card>
        </Container>
      )}

      {/* アカウント管理セクション */}
      <Container maxWidth="lg" sx={{ pb: 6 }}>
        {/* 先生への相談（#2028） */}
        {!isGuest && (
          <Card sx={{ mb: 3, borderRadius: 2 }}>
            <CardContent sx={{ p: 3, display: 'flex', alignItems: { sm: 'center' }, justifyContent: 'space-between', gap: 2, flexDirection: { xs: 'column', sm: 'row' } }}>
              <Box>
                <Typography variant="subtitle1" component="h2" fontWeight="bold">先生への相談</Typography>
                <Typography variant="body2" color="text.secondary">進路や就職活動のことを、学校の先生に質問できます</Typography>
              </Box>
              <Button variant="outlined" onClick={() => router.push('/consultations')} sx={{ flexShrink: 0 }}>相談する</Button>
            </CardContent>
          </Card>
        )}
        <Divider sx={{ my: 4 }} />
        <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 2 }}>
          <Box>
            <Typography variant="body2" color="text.secondary">
              プライバシーポリシー・データ利用について
            </Typography>
            <Button size="small" onClick={() => router.push('/privacy')} sx={{ p: 0, minWidth: 0, textDecoration: 'underline' }}>
              プライバシーポリシーを確認
            </Button>
          </Box>
          <Button
            variant="outlined"
            color="error"
            size="small"
            onClick={() => setDeleteDialogOpen(true)}
          >
            アカウントを退会する
          </Button>
        </Box>
      </Container>

      {/* アカウント削除確認ダイアログ */}
      <DeleteAccountDialog
        open={deleteDialogOpen}
        deleting={deleting}
        error={deleteError}
        onClose={() => {
          setDeleteDialogOpen(false)
          setDeleteError('')
        }}
        onConfirm={handleDeleteAccount}
      />

      {/* 保存成功トースト */}
      <Snackbar
        open={saved}
        autoHideDuration={SNACKBAR_AUTO_HIDE_MS}
        onClose={() => setSaved(false)}
        message="プロフィールを保存しました"
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
        // 下部ナビの上へ逃がす（#2222）
        sx={ABOVE_BOTTOM_NAV_SX}
      />
    </Box>
  )
}
