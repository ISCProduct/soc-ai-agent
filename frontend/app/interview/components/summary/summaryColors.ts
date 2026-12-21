import type { StudentThemeMode } from '@/lib/student-theme'
import { summaryColors } from '../../callTokens'

export function getSummaryColors(mode: StudentThemeMode, surface: 'light' | 'dark') {
  const colors = summaryColors(mode, surface)
  return {
    ...colors,
    isDark: surface === 'dark',
    paperBg: colors.paper,
    paperBorder: `1px solid ${colors.border}`,
    textPrimary: colors.ink,
    textSecondary: colors.soft,
    textMuted: colors.muted,
  }
}

export type SummaryColors = ReturnType<typeof getSummaryColors>
