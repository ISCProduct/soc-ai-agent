'use client'

import { Box, ButtonBase, Link as MuiLink, Stack, Typography } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import DescriptionIcon from '@mui/icons-material/Description'
import Link from 'next/link'
import { UI } from '@/lib/design/tokens'
import { ResumeStepper } from './ResumeStepper'

type ResumePageHeaderProps = {
  phase: 'input' | 'running' | 'result'
  /** ステッパーの今の位置 */
  step: 1 | 2 | 3
  prefilledCompany: string
  prefilledIndustry: string
  /** 結果画面の見出し下に出す「ファイル名・応募先・区分」 */
  fileName: string
  targetLabel: string
  candidateLabel: string
  /** 結果画面の「別の書類をレビューする」 */
  onReset: () => void
}

const backActionSx = { typography: 'button', alignSelf: 'flex-start', gap: 1, minHeight: 44, color: UI.inkSoft, borderRadius: 1 }

export function ResumePageHeader({
  phase,
  step,
  prefilledCompany,
  prefilledIndustry,
  fileName,
  targetLabel,
  candidateLabel,
  onReset,
}: ResumePageHeaderProps) {
  const result = phase === 'result'

  return (
    <Stack spacing={1.75} sx={{ pt: { xs: 2, md: 3.5 }, pb: { xs: 2, md: 3 } }}>
      {/* 戻るリンクもタップ領域を44px確保する（#1481） */}
      {result ? (
        <ButtonBase onClick={onReset} sx={backActionSx}>
          <ArrowBackIcon sx={{ width: 18, height: 18 }} />
          別の書類をレビューする
        </ButtonBase>
      ) : (
        <ButtonBase component={Link} href="/" sx={backActionSx}>
          <ArrowBackIcon sx={{ width: 18, height: 18 }} />
          ホームへ戻る
        </ButtonBase>
      )}
      <Typography
        variant="h4"
        component="h1"
        sx={{ lineHeight: 1.35, fontWeight: 700, color: UI.ink }}
      >
        {result ? 'レビュー結果' : '履歴書レビュー'}
      </Typography>
      {result ? (
        <Stack direction="row" alignItems="flex-start" spacing={1} sx={{ typography: 'caption', color: UI.inkSoft }}>
          <DescriptionIcon sx={{ width: 18, height: 18, mt: '3px' }} aria-hidden />
          <Box component="span">{[fileName, targetLabel ? `${targetLabel}向け` : '', candidateLabel].filter(Boolean).join(' ・ ')}</Box>
        </Stack>
      ) : (
        <>
          {phase === 'input' && (
            // 役割の一文。ES の設問ごとの添削と取り違えないよう相互にリンクする（SOCAIAGENT-1055）
            <Typography variant="body1" sx={{ lineHeight: 1.75, color: UI.inkSoft, maxWidth: 760 }}>
              履歴書の PDF を読み込み、全体を見直します。ES の設問ごとの文章を直したいときは「
              <MuiLink component={Link} href="/es-rewrite">ES添削・リライト</MuiLink>
              」へ。
            </Typography>
          )}
          {phase === 'input' && (
            <Typography variant="body1" sx={{ lineHeight: 1.75, color: UI.inkSoft, maxWidth: 760 }}>
              書類を読んで、直したほうがよい点を、書き換え案つきでお伝えします。結果は注釈つきPDFでも受け取れます。
            </Typography>
          )}
          {phase === 'input' && prefilledCompany && (
            <Box sx={{ px: 2, py: 1.5, bgcolor: UI.markTint, borderRadius: '8px', border: `1px solid ${UI.rule}`, maxWidth: 760 }}>
              <Typography sx={{ fontWeight: 700, color: UI.ink }}>
                {prefilledCompany}
                {prefilledIndustry ? `（${prefilledIndustry}）` : ''}向けのレビューです
              </Typography>
              <Typography variant="caption" sx={{ color: UI.inkSoft }}>
                企業の求める人材像を踏まえたアドバイスが反映されます
              </Typography>
            </Box>
          )}
          <ResumeStepper current={step} />
        </>
      )}
    </Stack>
  )
}
