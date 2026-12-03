'use client'

import { Box, MenuItem, Stack, TextField } from '@mui/material'
import { AdminPanel } from '@/components/admin/AdminPanel'
import type { MarketInfo } from '../types'

/** 「市場情報（任意）」。上場区分・証券コード・上場の有無 */
export function MarketInfoPanel({
  marketInfo,
  onChange,
}: {
  marketInfo: MarketInfo
  onChange: (next: MarketInfo) => void
}) {
  return (
    <AdminPanel title="市場情報（任意）">
      <Box sx={{ px: 2.5, py: 2 }}>
        <Stack spacing={2}>
          <TextField
            select
            label="上場区分"
            value={marketInfo.market_type}
            onChange={(e) => onChange({ ...marketInfo, market_type: e.target.value })}
            fullWidth
            size="small"
          >
            <MenuItem value="unlisted">非上場</MenuItem>
            <MenuItem value="prime">プライム</MenuItem>
            <MenuItem value="standard">スタンダード</MenuItem>
            <MenuItem value="growth">グロース</MenuItem>
          </TextField>
          <TextField
            label="証券コード"
            value={marketInfo.stock_code || ''}
            onChange={(e) => onChange({ ...marketInfo, stock_code: e.target.value })}
            fullWidth
            size="small"
          />
          <TextField
            select
            label="上場"
            value={marketInfo.is_listed ? 'yes' : 'no'}
            onChange={(e) => onChange({ ...marketInfo, is_listed: e.target.value === 'yes' })}
            fullWidth
            size="small"
          >
            <MenuItem value="no">非上場</MenuItem>
            <MenuItem value="yes">上場</MenuItem>
          </TextField>
        </Stack>
      </Box>
    </AdminPanel>
  )
}
