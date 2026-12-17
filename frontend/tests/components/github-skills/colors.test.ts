import { AXES_ORDER, RADAR_COLORS } from '@/components/github-skills/constants'
import { STUDENT_SURFACES, type StudentThemeMode } from '@/lib/student-theme'
import { contrast, over, parseColor } from '../../fixtures/contrast'

const modes: StudentThemeMode[] = ['comfortable', 'high-contrast']

describe('GitHub スキルのレーダーチャート配色', () => {
  it.each(modes)('%s: 軸ラベルと系列の形状が背景に対して読み取れる', (mode) => {
    const { categories, outline } = RADAR_COLORS[mode]
    const { nightStage } = STUDENT_SURFACES[mode]
    const { r, g, b } = parseColor(outline)
    const dataFill = over(`rgba(${r}, ${g}, ${b}, 0.25)`, nightStage)
    const dataBackground = `rgb(${dataFill.r}, ${dataFill.g}, ${dataFill.b})`
    const categoryColors = AXES_ORDER.map((axis) => categories[axis])

    expect(new Set(categoryColors).size).toBe(AXES_ORDER.length)
    for (const color of categoryColors) {
      expect(contrast(color, nightStage)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(color, dataBackground)).toBeGreaterThanOrEqual(3)
    }
    expect(contrast(outline, dataBackground)).toBeGreaterThanOrEqual(3)
  })
})
