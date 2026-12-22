'use client'

import React from 'react'
import {
  Box,
  Button,
  IconButton,
  Paper,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { Check, Mic, MicOff, Send } from '@mui/icons-material'
import styles from '../MuiChat.module.css'
import type { ChoiceOption } from '../types'
import {
  CHAT_ACCENT,
  CHAT_ACCENT_HOVER,
  CHAT_MESSAGE_MAX_CHARS,
  countChatChars,
  shouldSendChatOnKeyDown,
} from '../utils'
import { useSpeechInput } from '../hooks/useSpeechInput'

type ChatInputBarProps = {
  analysisComplete: boolean
  showChoiceButtons: boolean
  choiceOptions: ChoiceOption[]
  selectedChoiceValue: string | null
  input: string
  inputPlaceholder: string
  isLoading: boolean
  historyLoadError: string | null
  canSend: boolean
  inputRef: React.RefObject<HTMLTextAreaElement | null>
  onInputChange: (value: string) => void
  onSelectChoice: (value: string) => void
  onSend: () => void
  onOtherChoice: () => void
  onShowCompletionModal: () => void
}

/** 選択肢リスト・入力欄・分析完了ボタン */
export function ChatInputBar({
  analysisComplete,
  showChoiceButtons,
  choiceOptions,
  selectedChoiceValue,
  input,
  inputPlaceholder,
  isLoading,
  historyLoadError,
  canSend,
  inputRef,
  onInputChange,
  onSelectChoice,
  onSend,
  onOtherChoice,
  onShowCompletionModal,
}: ChatInputBarProps) {
  // 音声で入れた内容は自動送信しない。音声認識は誤りが珍しくないので、
  // 送る前に直せるよう入力欄へ入れる。既に入力があれば後ろへ足す。
  const charCount = countChatChars(input)
  const overLimit = charCount > CHAT_MESSAGE_MAX_CHARS
  // 上限を超えたら送らない（サーバーも 400 で断る / SOCAIAGENT-702）
  const sendable = canSend && !overLimit

  const speech = useSpeechInput((text) => {
    onInputChange(input ? `${input}${input.endsWith('。') ? '' : ' '}${text}` : text)
    inputRef.current?.focus()
  })

  return (
    <Box
      sx={{
        px: 2,
        py: showChoiceButtons ? 1.25 : 2,
        borderTop: '1px solid #e0e0e0',
        backgroundColor: '#fff',
      }}
    >
      {analysisComplete ? (
        <Box sx={{ textAlign: 'center' }}>
          <Button
            variant="contained"
            size="large"
            onClick={onShowCompletionModal}
            sx={{
              typography: 'button',
              py: 2,
              px: 4,
              fontWeight: 'bold',
              bgcolor: CHAT_ACCENT,
              '&:hover': { bgcolor: CHAT_ACCENT_HOVER },
            }}
          >
            結果を見る
          </Button>
          <Typography variant="caption" display="block" sx={{ mt: 1 }} color="text.secondary">
            あなたに最適な企業をマッチングしました
          </Typography>
        </Box>
      ) : (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
          {showChoiceButtons && (
            <Paper
              elevation={0}
              sx={{
                p: 1,
                borderRadius: 2,
                border: '1px solid #e0e0e0',
                backgroundColor: '#fafafa',
              }}
            >
              <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.75 }}>
                選んで送信できます。理由は任意です。
              </Typography>
              <Stack
                role="group"
                aria-label="回答の選択肢"
                spacing={0.5}
                sx={{
                  maxHeight: { xs: '34dvh', md: 220 },
                  overflowY: 'auto',
                }}
              >
                {choiceOptions.map((choice) => {
                  const isOtherChoice = choice.text.includes('その他')
                  const selected = selectedChoiceValue === choice.value
                  return (
                    <Button
                      key={`${choice.label}-${choice.text}`}
                      fullWidth
                      variant={selected ? 'contained' : 'outlined'}
                      aria-pressed={selected}
                      onClick={() => {
                        if (isOtherChoice) {
                          onOtherChoice()
                          return
                        }
                        onSelectChoice(choice.value)
                      }}
                      disabled={isLoading}
                      className={styles.choiceButton}
                      sx={{
                        typography: 'button',
                        borderRadius: 1.5,
                        ...(selected
                          ? {
                              bgcolor: CHAT_ACCENT,
                              color: '#fff',
                              fontWeight: 700,
                              '&:hover': { bgcolor: CHAT_ACCENT_HOVER },
                            }
                          : { fontWeight: 500 }),
                      }}
                    >
                      <Box
                        component="span"
                        sx={{
                          display: 'flex',
                          width: '100%',
                          alignItems: 'flex-start',
                          gap: 0.75,
                          textAlign: 'left',
                        }}
                      >
                        <Box component="span" sx={{ flex: 1 }}>
                          {choice.label}. {choice.text}
                        </Box>
                        {selected && <Check aria-hidden sx={{ width: 18, height: 18, flexShrink: 0 }} />}
                      </Box>
                    </Button>
                  )
                })}
              </Stack>
            </Paper>
          )}
          {/*
            聞き取れなかったときは、何が起きたかと次にできることを出す。
            マイクが使えなくてもキーボードで入力できることを必ず添える。
          */}
          {speech.error && (
            <Alert severity="warning" sx={{ mb: 1 }} role="status">
              {speech.error}
            </Alert>
          )}
          <Box sx={{ display: 'flex', gap: 1, alignItems: 'flex-end' }}>
            {/*
              音声入力。使えない環境（Firefox など）ではボタン自体を出さない。
              押せるのに動かない状態より、無い方が分かりやすい。
              アイコンだけのボタンなので aria-label と Tooltip を付ける（§17）。
            */}
            {speech.supported && (
              <Tooltip
                title={
                  speech.listening
                    ? '音声入力を止める'
                    : speech.local
                      ? // 端末内で処理しているときだけそう書く。
                        // クラウドへ送っているのに「端末内」と書くと嘘になる。
                        '音声で入力する（この端末内で処理します）'
                      : '音声で入力する'
                }
              >
                <span>
                  <IconButton
                    onClick={() => (speech.listening ? speech.stop() : speech.start())}
                    disabled={isLoading || !!historyLoadError}
                    aria-label={speech.listening ? '音声入力を止める' : '音声で入力する'}
                    aria-pressed={speech.listening}
                    sx={{
                      width: 44,
                      height: 44,
                      mb: 0.5,
                      color: speech.listening ? CHAT_ACCENT : 'text.secondary',
                    }}
                  >
                    {speech.listening ? <Mic /> : <MicOff />}
                  </IconButton>
                </span>
              </Tooltip>
            )}
            <TextField
              fullWidth
              multiline
              minRows={showChoiceButtons ? 1 : 2}
              maxRows={showChoiceButtons ? 3 : 6}
              placeholder={inputPlaceholder}
              // placeholder は入力すると消えるので、読み上げの名前を付ける（SOCAIAGENT-1021）
              slotProps={{ htmlInput: { 'aria-label': 'メッセージを入力' } }}
              value={input}
              onChange={(e) => {
                onInputChange(e.target.value)
              }}
              onKeyDown={(e) => {
                if (shouldSendChatOnKeyDown(e)) {
                  e.preventDefault()
                  if (sendable) onSend()
                }
              }}
              disabled={isLoading || !!historyLoadError}
              size="small"
              inputRef={inputRef}
              error={overLimit}
              helperText={
                <Box component="span" sx={{ display: 'flex', justifyContent: 'space-between', gap: 1 }}>
                  <span>
                    {overLimit
                      ? `文字数が上限を超えています（${CHAT_MESSAGE_MAX_CHARS}字まで）`
                      : showChoiceButtons
                        ? 'Ctrl+Enterで送信'
                        : '改行: Enter　／　送信: Ctrl+Enter（Mac は ⌘+Enter）'}
                  </span>
                  <Box component="span" sx={{ flexShrink: 0, fontVariantNumeric: 'tabular-nums' }}>
                    {`${charCount} / ${CHAT_MESSAGE_MAX_CHARS}`}
                  </Box>
                </Box>
              }
              FormHelperTextProps={{ sx: { mx: 0.5 } }}
              sx={{
                '& .MuiOutlinedInput-root': {
                  borderRadius: 2,
                  alignItems: 'flex-start',
                },
              }}
            />
            {/*
              送信もアイコンだけのボタンなので、見える手がかりとして Tooltip を付ける（#2214）。押せる範囲の 44px はテーマで付く。
              押せないとき（disabled）も Tooltip が出るよう span で包む（音声入力と同じ）。
              読み上げの名前はボタンの aria-label（メッセージを送信）が持つ。Tooltip は span に付くので、ボタンの名前・説明にはならない。
            */}
            <Tooltip title="送信">
              <span style={{ display: 'inline-flex' }}>
                <IconButton
                  color="primary"
                  onClick={() => onSend()}
                  disabled={!sendable || isLoading || !!historyLoadError}
                  aria-label="メッセージを送信"
                  sx={{
                    bgcolor: CHAT_ACCENT,
                    color: '#fff',
                    mb: 2.5,
                    '&:hover': {
                      bgcolor: CHAT_ACCENT_HOVER,
                    },
                    '&.Mui-disabled': {
                      bgcolor: '#e0e0e0',
                    },
                  }}
                >
                  <Send />
                </IconButton>
              </span>
            </Tooltip>
          </Box>
        </Box>
      )}
    </Box>
  )
}
