import { UI } from '@/lib/design/tokens'

export function getSummaryColors(isDark: boolean) {
  return {
    isDark,
    paperBg: isDark ? UI.nightPanel : '#fff',
    paperBorder: isDark ? '1px solid rgba(255,255,255,0.08)' : `1px solid ${UI.ruleSoft}`,
    textPrimary: isDark ? UI.nightInk : UI.ink,
    textSecondary: isDark ? UI.nightSoft : UI.inkSoft,
    textMuted: isDark ? UI.nightMuted : UI.inkFaint,
  }
}

export type SummaryColors = ReturnType<typeof getSummaryColors>
