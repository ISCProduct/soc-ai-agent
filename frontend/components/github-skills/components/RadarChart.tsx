import { UI } from '@/lib/design/tokens'
import { AXES_ORDER, CATEGORY_LABELS, type RadarColors } from '../constants'
import {
  buildRadarAxisLabels,
  buildRadarDataPolygon,
  buildRadarGridPolygons,
  radarPointOnAxis,
} from '../utils'
import type { RadarChartProps } from '../types'

const DEFAULT_SIZE = 240
const LABEL_GUTTER_RATIO = 0.1
export const RADAR_CHART_WIDTH = DEFAULT_SIZE * (1 + 2 * LABEL_GUTTER_RATIO)

export function RadarChart({
  scores,
  size = DEFAULT_SIZE,
  colors,
}: RadarChartProps & { colors: RadarColors }) {
  const center = size / 2
  const radius = size * 0.38
  const n = AXES_ORDER.length
  const scoreMap = Object.fromEntries(scores.map(s => [s.Category, s.Score]))

  const gridPolygons = buildRadarGridPolygons(center, radius, n)
  const dataPoints = buildRadarDataPolygon(scores, center, radius)
  const labels = buildRadarAxisLabels(center, radius, 22, CATEGORY_LABELS, colors.categories)
  // 両端の軸ラベル用の余白を含めて等倍で描き、狭い画面では全体を縮める。
  const labelGutter = size * LABEL_GUTTER_RATIO
  const width = size + 2 * labelGutter

  return (
    <svg
      width={width}
      height={size}
      viewBox={`${-labelGutter} 0 ${width} ${size}`}
      style={{ display: 'block', maxWidth: '100%', height: 'auto' }}
      aria-hidden="true"
    >
      {gridPolygons.map((pts, i) => (
        <polygon
          key={i}
          points={pts}
          fill="none"
          stroke={UI.nightMuted}
          strokeOpacity="0.6"
          strokeWidth="1"
          strokeDasharray={i < gridPolygons.length - 1 ? '3,3' : undefined}
        />
      ))}
      {AXES_ORDER.map((_, i) => {
        const outer = radarPointOnAxis(i, 1, center, radius, n)
        return (
          <line
            key={i}
            x1={center}
            y1={center}
            x2={outer.x}
            y2={outer.y}
            stroke={UI.nightMuted}
            strokeOpacity="0.6"
            strokeWidth="1"
          />
        )
      })}
      <polygon
        points={dataPoints}
        fill={colors.outline}
        fillOpacity="0.25"
        stroke={colors.outline}
        strokeWidth="2"
      />
      {AXES_ORDER.map((cat, i) => {
        const score = scoreMap[cat] ?? 0
        const p = radarPointOnAxis(i, score / 100, center, radius, n)
        return (
          <circle
            key={i}
            cx={p.x}
            cy={p.y}
            r="4"
            fill={colors.categories[cat]}
          />
        )
      })}
      {labels.map((l, i) => (
        <text
          key={i}
          x={l.x}
          y={l.y}
          textAnchor="middle"
          dominantBaseline="middle"
          fontSize="10"
          fill={l.color}
          fontWeight="600"
        >
          {l.label}
        </text>
      ))}
    </svg>
  )
}
