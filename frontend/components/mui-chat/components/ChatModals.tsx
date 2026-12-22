'use client'

import NextLink from 'next/link'
import {
  Box,
  Button,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogActions,
  Link,
  Typography,
} from '@mui/material'
import { UI } from '@/lib/design/tokens'

type ChatModalsProps = {
  showCompletionModal: boolean
  showEndChatModal: boolean
  showTerminationModal: boolean
  allPhasesCompleted: boolean
  onContinueChat: () => void
  onViewResults: () => void
  onCancelEndChat: () => void
  onConfirmEndChat: () => void
  /** 強制終了モーダルの「新しく始める」。既定はブラウザ側のセッションの記録を消して読み込み直す。 */
  onStartNewSession?: () => void
}

/**
 * 新しく始める（ブラウザ側に持っている、いまのセッションの記録を消して、ページを読み込み直す）。
 * サーバーの会話は消さない。これまでの会話はチャット履歴（/chat-history）から見られる。
 */
function startNewSession() {
  sessionStorage.removeItem('chatSessionId')
  localStorage.removeItem('currentSessionId')
  window.location.reload()
}

/** 完了 / 終了確認 / 強制終了のダイアログ群 */
export function ChatModals({
  showCompletionModal,
  showEndChatModal,
  showTerminationModal,
  allPhasesCompleted,
  onContinueChat,
  onViewResults,
  onCancelEndChat,
  onConfirmEndChat,
  onStartNewSession = startNewSession,
}: ChatModalsProps) {
  return (
    <>
      {/* 分析完了モーダル */}
      <Dialog
        open={showCompletionModal}
        aria-labelledby="chat-completion-title"
        // 全フェーズを終えた後は、続けるチャットが無い（「チャットを続ける」も出さない）ので、意図して閉じない。
        // 閉じると、次にすることの無い画面に戻ってしまう。押せる操作「結果を見る」を必ず残す（キーボードでも届く）。
        onClose={allPhasesCompleted ? undefined : onContinueChat}
        maxWidth="sm"
        fullWidth
        PaperProps={{
          sx: {
            borderRadius: 2,
            p: 2,
          },
        }}
      >
        <DialogTitle id="chat-completion-title" sx={{ textAlign: 'center', pb: 1 }}>
          <Typography variant="h5" component="div" sx={{ fontWeight: 'bold', color: 'primary.main' }}>
            聞き取りが終わりました
          </Typography>
        </DialogTitle>
        <DialogContent sx={{ pt: 2, pb: 2 }}>
          <Typography variant="body1" sx={{ textAlign: 'center', mb: 2 }}>
            {allPhasesCompleted
              ? '回答をもとに、近い企業を並べました。'
              : 'ここまでの回答をもとに、近い企業を並べました。会話を続けると根拠が増えます。'}
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center' }}>
            結果ページで詳細な企業情報を確認できます。
          </Typography>
        </DialogContent>
        <DialogActions sx={{ justifyContent: 'center', gap: 2, pb: 2 }}>
          {!allPhasesCompleted && (
            <Button
              onClick={onContinueChat}
              variant="outlined"
              size="large"
              sx={{ minWidth: 140 }}
            >
              チャットを続ける
            </Button>
          )}
          <Button
            onClick={onViewResults}
            variant="contained"
            size="large"
            sx={{ minWidth: 140 }}
          >
            結果を見る
          </Button>
        </DialogActions>
      </Dialog>

      {/* チャット終了確認モーダル */}
      <Dialog
        open={showEndChatModal}
        aria-labelledby="chat-end-confirm-title"
        onClose={onCancelEndChat}
        maxWidth="sm"
        fullWidth
        PaperProps={{
          sx: {
            borderRadius: 2,
            p: 2,
          },
        }}
      >
        <DialogTitle id="chat-end-confirm-title" sx={{ textAlign: 'center', pb: 1 }}>
          <Typography variant="h5" component="div" sx={{ fontWeight: 'bold', color: UI.flag }}>
            チャットを終了しますか？
          </Typography>
        </DialogTitle>
        <DialogContent sx={{ pt: 2, pb: 2 }}>
          {/*
            SOCAIAGENT-1013: 以前は「会話履歴が削除されます」と出していたが誤り。終了で消えるのはブラウザ側の
            記録だけで、サーバーの会話は残り、チャット履歴から見直し・再開できる。実際の動作と行き先を書く。
          */}
          <Typography variant="body1" sx={{ textAlign: 'center', mb: 2 }}>
            この画面の会話を閉じて、新しく始めます。
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center' }}>
            これまでの会話は
            <Link component={NextLink} href="/chat-history">
              チャット履歴
            </Link>
            から見られます。
          </Typography>
        </DialogContent>
        <DialogActions sx={{ justifyContent: 'center', gap: 2, pb: 2 }}>
          <Button
            onClick={onCancelEndChat}
            variant="outlined"
            size="large"
            sx={{ minWidth: 140 }}
          >
            キャンセル
          </Button>
          <Button
            onClick={onConfirmEndChat}
            variant="contained"
            color="error"
            size="large"
            sx={{ minWidth: 140 }}
          >
            終了する
          </Button>
        </DialogActions>
      </Dialog>

      {/* 強制終了モーダル（3回の無効回答） */}
      <Dialog
        open={showTerminationModal}
        aria-labelledby="chat-termination-title"
        // このセッションは続けられない（サーバー側で終了済み）ので、意図して閉じない（Esc・幕のタップでも閉じない）。
        // 閉じられない理由を画面の文で示し、押せる操作「新しく始める」を必ず残す（開いたときにフォーカスを置く）。
        onClose={() => {}}
        disableEscapeKeyDown
        maxWidth="sm"
        fullWidth
        PaperProps={{
          sx: {
            borderRadius: 2,
            p: 2,
          },
        }}
      >
        <DialogTitle id="chat-termination-title" sx={{ textAlign: 'center', pb: 1 }}>
          <Typography variant="h5" component="div" sx={{ fontWeight: 'bold', color: 'error.main' }}>
            ⚠️ チャットを終了します
          </Typography>
        </DialogTitle>
        <DialogContent sx={{ pt: 2, pb: 2 }}>
          <Typography
            variant="body1"
            sx={{ textAlign: 'center', mb: 2, color: 'error.main', fontWeight: 'bold' }}
          >
            うまく受け取れない回答が続いたため、このチャットを終了しました。
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center', mb: 1 }}>
            新しく始めれば、最初からやり直せます。
          </Typography>
          {/*
            「現在の回答内容は保存されていません」と出していたが誤り。
            TerminateSession は is_terminated を立てるだけで、chat_messages も
            スコアも消していない。続きができないだけ。失われたと伝えると再開をためらう。
          */}
          <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center' }}>
            ここまでの回答は残っています。答えにくい質問が続くときは、先生にも相談してみてください。
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center', mt: 1 }}>
            このチャットは続けられないため、この画面は閉じられません。下のボタンから新しく始めてください。
          </Typography>
        </DialogContent>
        <DialogActions sx={{ justifyContent: 'center', pb: 2 }}>
          <Button
            onClick={onStartNewSession}
            variant="contained"
            color="error"
            size="large"
            sx={{ minWidth: 180 }}
            autoFocus
          >
            新しく始める
          </Button>
        </DialogActions>
      </Dialog>
    </>
  )
}
