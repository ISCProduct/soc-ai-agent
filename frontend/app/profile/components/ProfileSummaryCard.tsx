'use client'

import { Avatar, Box, Card, CardContent, Chip, Typography } from '@mui/material'
import type { User } from '@/lib/auth'

type Props = {
  user: User
  /** 入力中の名前（保存前でも見出しに出す） */
  name: string
  targetLevel: string
  /** 学校名の入力欄が空なら、学校名の行を出さない */
  schoolName: string
  displaySchoolName: string
}

/** プロフィールの見出しのカード（アバター・名前・連携・区分・メール・学校） */
export function ProfileSummaryCard({ user, name, targetLevel, schoolName, displaySchoolName }: Props) {
  const avatarLetter = name.trim() ? name.trim()[0].toUpperCase() : user.email[0].toUpperCase()
  const isGitHubUser = user.oauth_provider === 'github'

  return (
    <Card sx={{ mb: 3, borderRadius: 2 }}>
      <CardContent sx={{ p: 3 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 2.5, flexWrap: 'wrap' }}>
          <Avatar
            src={user.avatar_url || undefined}
            // 名前はすぐ横の見出しで読まれるので、アイコンは飾りとして読み上げない（SOCAIAGENT-1021）
            alt=""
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
                {displaySchoolName}
              </Typography>
            )}
          </Box>
        </Box>
      </CardContent>
    </Card>
  )
}
