'use client'

import { Box, Typography, useTheme } from '@mui/material'
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

export default function CostBarChart({
  data,
  valueKey,
  labelKey,
}: {
  data: Record<string, unknown>[]
  valueKey: string
  labelKey: string
}) {
  const theme = useTheme()
  if (data.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary" align="center" sx={{ py: 4 }}>
        データなし
      </Typography>
    )
  }
  return (
    <Box sx={{ height: 224, mt: 1 }}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
          <CartesianGrid strokeDasharray="3 3" stroke={theme.palette.divider} vertical={false} />
          <XAxis
            dataKey={labelKey}
            tick={{ fontSize: 11 }}
            tickLine={false}
            axisLine={{ stroke: theme.palette.divider }}
          />
          <YAxis
            tick={{ fontSize: 11 }}
            tickLine={false}
            axisLine={false}
            width={64}
            tickFormatter={(v: number) => `$${v.toFixed(2)}`}
          />
          <Tooltip
            formatter={(value: number) => [`$${value.toFixed(4)}`, 'コスト']}
            contentStyle={{ fontSize: 12, borderRadius: 8 }}
          />
          <Bar dataKey={valueKey} fill={theme.palette.primary.main} radius={[3, 3, 0, 0]} />
        </BarChart>
      </ResponsiveContainer>
    </Box>
  )
}
