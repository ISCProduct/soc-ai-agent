import { Box } from '@mui/material'
import { UI } from '@/lib/design/tokens'

type LegendItem = { label: string; sample: { borderTop?: string; border?: string; height?: number } }

const line = (style: 'solid' | 'dashed' | 'dotted', color: string, width = 2): LegendItem['sample'] => ({ borderTop: `${width}px ${style} ${color}` })

const ITEMS: Record<'capital' | 'business', LegendItem[]> = {
  capital: [
    { label: '実線: 子会社（矢印は親→子）', sample: line('solid', UI.inkSoft) },
    { label: '破線: 関連会社', sample: line('dashed', UI.inkSoft) },
    { label: '数字: 出典のある保有割合', sample: {} },
  ],
  business: [
    { label: '線: 取引（矢印は取引の向き）', sample: line('solid', UI.mark) },
    { label: '点線: 親会社からの出資', sample: line('dotted', UI.inkFaint, 1) },
  ],
}

// 起点だけが太枠・ほかは細枠（createDiagramData / CompanyDiagram のノードの枠と同じ太さ）
const COMMON: LegendItem[] = [
  { label: '太枠: 表示中の企業（起点）', sample: { border: `3px solid ${UI.flag}`, height: 12 } },
  { label: '枠の色とラベル: 市場区分', sample: { border: `1px solid ${UI.inkSoft}`, height: 12 } },
]

/**
 * 企業詳細と診断結果の関係図で共通の凡例（SOCAIAGENT-1099）。
 * 1行 = 線や枠の見本 + ラベル（Figma の LegendLine）。文言と並びはここだけで持つ。
 */
export function RelationLegend({ type }: { type: 'capital' | 'business' }) {
  return (
    <Box component="section" aria-label="凡例: 線と枠の意味" sx={{ display: 'flex', gap: 2, flexWrap: 'wrap', fontSize: '14px', color: 'text.secondary', mb: 1 }}>
      {[...ITEMS[type], ...COMMON].map(({ label, sample }) => (
        <Box key={label} sx={{ display: 'flex', alignItems: 'center', gap: 0.75 }}>
          {Object.keys(sample).length > 0 && <Box aria-hidden sx={{ width: 28, boxSizing: 'border-box', ...sample }} />}
          <span>{label}</span>
        </Box>
      ))}
    </Box>
  )
}
