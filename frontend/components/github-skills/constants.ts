import { UI } from '@/lib/design/tokens'
import type { StudentThemeMode } from '@/lib/student-theme'

// 高コントラストで有効・無効の文字色が同じときも、形で無効状態を示す。
export const DISABLED_TEXT_BUTTON_SX = {
  color: UI.nightMuted,
  outline: '1px dashed currentColor',
  outlineOffset: '-1px',
}

export const AXES_ORDER = ['Frontend', 'Backend', 'Infrastructure', 'Database', 'Other'] as const

export type RadarColors = {
  categories: Record<(typeof AXES_ORDER)[number], string>
  outline: string
}

// 暗い面の上で軸ラベル・点・凡例に使う系列色。高コントラストでは各色を明るくする。
export const RADAR_COLORS: Record<StudentThemeMode, RadarColors> = {
  comfortable: {
    categories: {
      Frontend: '#4FC3F7',
      Backend: '#81C784',
      Infrastructure: '#FFB74D',
      Database: '#F48FB1',
      Other: '#CE93D8',
    },
    outline: '#4FC3F7',
  },
  'high-contrast': {
    categories: {
      Frontend: '#8DEBFF',
      Backend: '#A9F0A7',
      Infrastructure: '#FFDC85',
      Database: '#FFA9CF',
      Other: '#DEBEFF',
    },
    outline: '#8DEBFF',
  },
}

export const CATEGORY_LABELS: Record<string, string> = {
  Frontend:       'フロントエンド',
  Backend:        'バックエンド',
  Infrastructure: 'インフラ',
  Database:       'DB',
  Other:          'その他',
}
