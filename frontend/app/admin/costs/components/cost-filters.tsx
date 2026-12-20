import { ToggleButton, ToggleButtonGroup } from '@mui/material'
import { BREAKDOWN_AXES, DAY_RANGES, type BreakdownAxis, type DayRange } from '../cost-types'

const dayOptions = DAY_RANGES.map((days) => ({ value: days, label: `${days}日` }))

export function DayRangeFilter({ value, onChange }: { value: DayRange; onChange: (value: DayRange) => void }) {
  return <Segmented label="集計の期間" value={value} options={dayOptions} onChange={onChange} />
}

export function BreakdownFilter({
  value,
  onChange,
}: {
  value: BreakdownAxis
  onChange: (value: BreakdownAxis) => void
}) {
  return <Segmented label="内訳の軸" value={value} options={BREAKDOWN_AXES} onChange={onChange} />
}

/** 期間・内訳の軸の切り替え。押されている方は aria-pressed で分かる */
function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  label,
}: {
  value: T
  options: readonly { value: T; label: string }[]
  onChange: (value: T) => void
  label: string
}) {
  return (
    <ToggleButtonGroup
      exclusive
      size="small"
      color="primary"
      value={value}
      aria-label={label}
      // 押されているボタンをもう一度押すと null が来る。選択を外さない
      onChange={(_e, next: T | null) => {
        if (next !== null) onChange(next)
      }}
    >
      {options.map((o) => (
        <ToggleButton key={String(o.value)} value={o.value} sx={{ px: 1.5, py: 0.5 }}>
          {o.label}
        </ToggleButton>
      ))}
    </ToggleButtonGroup>
  )
}
