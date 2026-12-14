'use client'

import Link from 'next/link'
import { Box, Button, LinearProgress, Link as MuiLink, Typography } from '@mui/material'
import styles from '../MuiChat.module.css'
import { CHAT_ACCENT, CHAT_BRAND } from '../utils'
import type { ProgressTotals } from '../types'

type ChatHeaderProps = {
  progressTotals: ProgressTotals | null
  questionCount: number
  totalQuestions: number
  /** 目安の回答数を超えても判定できていないとき。暫定の結果を見る導線を出す（質問は続けられる） */
  suggestProvisional?: boolean
  onViewProvisional?: () => void
  onEndChat: () => void
}

/** チャット上部のタイトル・進捗・終了ボタン */
export function ChatHeader({
  progressTotals,
  questionCount,
  totalQuestions,
  suggestProvisional = false,
  onViewProvisional,
  onEndChat,
}: ChatHeaderProps) {
  const required = progressTotals?.required ?? Math.max(1, totalQuestions)
  const percent =
    progressTotals?.percent ?? Math.min(100, Math.round((questionCount / required) * 100))

  return (
    <Box className={styles.chatHeader}>
      <Box sx={{ minWidth: 0, flex: 1, pr: 1 }}>
        {/*
          「AI適性診断 — 0/15問（0%）」をやめた。
          学生が見たいのは「あと何問か」であって、何が診断しているかではない。
          %は棒グラフが同じことを示しているので数字からは外す。
        */}
        {/*
          チャット画面の見出し（#1479）。
          このタイトルはモバイルでは display:none で、代わりに app/page-content.tsx の
          モバイルヘッダー側が h1 を担う。両方が同時に見えることはない。
        */}
        <Typography variant="h5" component="h1" className={styles.chatTitle}>
          <MuiLink component={Link} href="/" color="inherit" underline="hover">IT業界キャリアエージェント</MuiLink>
        </Typography>
        <Typography variant="body2" color="text.secondary" className={styles.chatProgress}>
          判定の進み具合 {percent}%
        </Typography>
        <LinearProgress
          variant="determinate"
          value={percent}
          sx={{
            mt: 1,
            height: 6,
            borderRadius: 3,
            bgcolor: 'rgba(236,91,19,0.12)',
            '& .MuiLinearProgress-bar': { bgcolor: CHAT_BRAND },
          }}
        />
        {suggestProvisional && onViewProvisional && (
          <Button variant="text" size="small" onClick={onViewProvisional} sx={{ mt: 0.5, px: 0, color: CHAT_ACCENT }}>
            いまの暫定の結果を見る
          </Button>
        )}
      </Box>
      <Button
        variant="outlined"
        size="small"
        onClick={onEndChat}
        className={styles.endButton}
        // 文字色は青。橙の文字は白地で 3.46:1 しかなく AA を満たさない。
        sx={{ borderColor: CHAT_ACCENT, color: CHAT_ACCENT, flexShrink: 0 }}
      >
        終了
      </Button>
    </Box>
  )
}
