import { Box, Typography } from '@mui/material'

import { UTTERANCE_SAVE_FAILED_MESSAGE } from '../../utteranceSave'
import { CALL } from '../../callTokens'

interface Props {
  /** 残り時間の警告文。出さないときは null */
  warningText: string | null
  sessionEnded: boolean
  utteranceSaveFailed: boolean
  /** 回答の送信が失敗している間 true */
  turnFailed: boolean
  /** 音声縮退・テキスト継続の案内（#1831）。出さないときは null */
  voiceDegradeText?: string | null
}

export const TURN_FAILED_MESSAGE = '回答を送れませんでした。もう一度話してください'

/** タイルの上に積む通知。面接は止めずに知らせるだけ。 */
export default function NoticeBanners({ warningText, sessionEnded, utteranceSaveFailed, turnFailed, voiceDegradeText }: Props) {
  if (!warningText && !utteranceSaveFailed && !turnFailed && !voiceDegradeText) return null
  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, px: 1.5, pt: 1.5, flexShrink: 0 }}>
      {warningText && (
        <Typography role="status" sx={{ px: 2, py: 0.75, borderRadius: 1, fontSize: 13, fontWeight: 600, color: CALL.onStatus, bgcolor: sessionEnded ? CALL.danger : 'warning.dark' }}>
          {warningText}
        </Typography>
      )}
      {voiceDegradeText && (
        <Typography role="status" sx={{ px: 2, py: 0.75, borderRadius: 1, fontSize: 13, fontWeight: 600, color: CALL.ink, bgcolor: CALL.panel, border: `1px solid ${CALL.line}` }}>
          {voiceDegradeText}
        </Typography>
      )}
      {/* 発話保存の失敗を面接中に見せる（#1476）。面接は続行できるため止めない */}
      {utteranceSaveFailed && (
        <Typography role="alert" sx={{ px: 2, py: 0.75, borderRadius: 1, fontSize: 13, color: CALL.onStatus, bgcolor: CALL.danger }}>
          {UTTERANCE_SAVE_FAILED_MESSAGE}
        </Typography>
      )}
      {/* 回答の送信失敗を面接中に見せる（SOCAIAGENT-800）。面接は続行できるので止めない */}
      {turnFailed && (
        <Typography role="alert" sx={{ px: 2, py: 0.75, borderRadius: 1, fontSize: 13, fontWeight: 600, color: CALL.onStatus, bgcolor: 'warning.dark' }}>
          {TURN_FAILED_MESSAGE}
        </Typography>
      )}
    </Box>
  )
}
