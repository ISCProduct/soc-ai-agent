'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { Box, Button, Card, CardContent, Divider, MenuItem, TextField, Typography } from '@mui/material'
import PersonIcon from '@mui/icons-material/Person'
import SchoolIcon from '@mui/icons-material/School'
import EmojiEventsIcon from '@mui/icons-material/EmojiEvents'
import SaveIcon from '@mui/icons-material/Save'
import { Alert } from '@/components/common/Alert'
import { CERTIFICATION_OPTIONS } from '@/lib/profile'
import { type ProfileForm } from '../useProfileForm'

type Props = {
  form: ProfileForm
  onSubmit: () => void
}

function SectionLabel({ icon, children }: { icon: React.ReactNode; children: React.ReactNode }) {
  return (
    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
      {icon}
      <Typography variant="body2" fontWeight="bold" color="text.secondary">
        {children}
      </Typography>
    </Box>
  )
}

const SECTION_ICON_SX = { fontSize: 16, color: 'text.secondary' }

/** プロフィールの編集フォーム（基本情報・学校・資格） */
export function ProfileEditForm({ form, onSubmit }: Props) {
  const { values, isFirstTime, error, saving } = form

  return (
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
          <ErrorAlert error={error} sx={{ mb: 2 }} onClose={form.dismissError} />
        )}

        <Box
          component="form"
          onSubmit={(e: React.FormEvent) => {
            e.preventDefault()
            onSubmit()
          }}
        >
          <SectionLabel icon={<PersonIcon sx={SECTION_ICON_SX} />}>基本情報</SectionLabel>
          {/* 入力欄は size="small"（高さ約40px）にしない。押せる範囲を 44px 以上にする（#2214） */}
          <TextField
            fullWidth
            label="名前"
            value={values.name}
            onChange={(e) => form.setName(e.target.value)}
            required
            sx={{ mb: 2 }}
          />
          <TextField
            fullWidth
            select
            label="区分"
            value={values.targetLevel}
            onChange={(e) => form.setTargetLevel(e.target.value)}
            sx={{ mb: 3 }}
          >
            <MenuItem value="新卒">新卒</MenuItem>
            <MenuItem value="中途">中途</MenuItem>
          </TextField>

          <Divider sx={{ mb: 2 }} />

          <SectionLabel icon={<SchoolIcon sx={SECTION_ICON_SX} />}>学校</SectionLabel>
          <TextField
            fullWidth
            select
            label="学校名"
            value={values.schoolOption}
            onChange={(e) => form.setSchoolOption(e.target.value)}
            required
            helperText={
              form.schoolsStatus === 'loading'
                ? '学校の一覧を読み込んでいます'
                : form.schoolsStatus === 'error'
                  ? '学校の一覧を読み込めませんでした。「その他」を選んで学校名を入力してください'
                  : ' '
            }
            sx={{ mb: 2 }}
          >
            {form.schoolOptions.map((school) => (
              <MenuItem key={school} value={school}>
                {school}
              </MenuItem>
            ))}
            <MenuItem value="other">その他</MenuItem>
          </TextField>
          {values.schoolOption === 'other' && (
            <TextField
              fullWidth
              label="学校名（その他）"
              value={values.schoolName}
              onChange={(e) => form.setSchoolName(e.target.value)}
              required
              sx={{ mb: 2 }}
            />
          )}

          <Divider sx={{ mb: 2 }} />

          <SectionLabel icon={<EmojiEventsIcon sx={SECTION_ICON_SX} />}>資格</SectionLabel>
          <TextField
            fullWidth
            select
            label="取得資格"
            value={values.certificationsAcquired}
            onChange={(e) =>
              form.setCertificationsAcquired(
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
            value={values.certificationsInProgress}
            onChange={(e) => form.setCertificationsInProgress(e.target.value)}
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
            disabled={saving}
            startIcon={<SaveIcon />}
          >
            {saving ? '保存中...' : isFirstTime ? '登録して診断を始める' : '保存する'}
          </Button>
        </Box>
      </CardContent>
    </Card>
  )
}
