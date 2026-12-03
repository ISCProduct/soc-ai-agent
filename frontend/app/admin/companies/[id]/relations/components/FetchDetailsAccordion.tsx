'use client'

import { Accordion, AccordionDetails, AccordionSummary, Box, Chip, Stack, Typography } from '@mui/material'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import { formatFetchedAt } from '../types'

/** 「詳しい取得情報」。取得元・確信度・モデルと最終取得の日時（通常は開かなくてよい） */
export function FetchDetailsAccordion({
  sourceType,
  confidence,
  modelUsed,
  relationsFetchedAt,
}: {
  sourceType: string
  confidence: string
  modelUsed: string
  relationsFetchedAt: string | null
}) {
  return (
    <Accordion
      disableGutters
      elevation={0}
      sx={{
        border: '1px solid',
        borderColor: 'divider',
        borderRadius: 1,
        '&:before': { display: 'none' },
        overflow: 'hidden',
      }}
    >
      <AccordionSummary expandIcon={<ExpandMoreIcon />}>
        <Box>
          <Typography fontWeight={700}>詳しい取得情報</Typography>
          <Typography variant="body2" color="text.secondary">
            通常は開かなくて大丈夫です
          </Typography>
        </Box>
      </AccordionSummary>
      <AccordionDetails>
        <Stack spacing={1}>
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            <Chip size="small" label={`取得元: ${sourceType || '-'}`} />
            <Chip size="small" label={`確信度: ${confidence || '-'}`} />
            <Chip size="small" label={`モデル: ${modelUsed || '-'}`} />
          </Stack>
          <Typography variant="body2" color="text.secondary">
            関連情報の最終取得: {formatFetchedAt(relationsFetchedAt)}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            関係・市場情報は約60日間キャッシュされます。月次の情報取得上限はコスト画面で確認できます。
          </Typography>
        </Stack>
      </AccordionDetails>
    </Accordion>
  )
}
