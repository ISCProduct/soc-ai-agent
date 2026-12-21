'use client'

import { Box, Button, LinearProgress, Typography } from '@mui/material'
import { visuallyHidden } from '@mui/utils'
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
        <Typography
          variant="h5"
          component="h1"
          sx={(theme) => ({
            fontSize: '1.35rem',
            fontWeight: 600,
            [theme.breakpoints.down('md')]: visuallyHidden,
          })}
        >
          キャリア相談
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
