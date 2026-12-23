import { Box, Container, Typography, Divider } from '@mui/material'
import { formatDate } from '@/lib/i18n/format'
import type { WhatsNewEntry } from '@/lib/whats-new-data'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'

interface WhatsNewViewProps {
  entries: WhatsNewEntry[]
  error: boolean
}

export function WhatsNewView({ entries, error }: WhatsNewViewProps) {
  return (
    <>
      <Typography variant="h4" component="h1" fontWeight="bold" gutterBottom>
        更新情報
      </Typography>
      <Divider sx={{ my: 3 }} />

      {error ? (
        <Typography variant="body1" color="text.secondary">
          更新情報の取得に失敗しました。時間をおいて再度お試しください。
        </Typography>
      ) : entries.length === 0 ? (
        <Typography variant="body1" color="text.secondary">
          更新情報はまだありません。
        </Typography>
      ) : (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
          {entries.map((entry) => (
            <Box key={entry.merged_at + entry.title}>
              <Typography variant="caption" color="text.secondary">
                {formatDate(entry.merged_at)}
              </Typography>
              <Typography variant="h6" component="h2" fontWeight="bold">
                {entry.title}
              </Typography>
              <Typography variant="body1" color="text.secondary" sx={{ mt: 0.5 }}>
                {entry.summary}
              </Typography>
            </Box>
          ))}
        </Box>
      )}
      {/* 固定の下部ナビに末尾が隠れないようにする（#1570） */}
      <BottomNavSpacer />
    </>
  )
}
