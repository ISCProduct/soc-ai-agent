import { alpha } from '@mui/material/styles'
import { STUDENT_SURFACES, type StudentThemeMode } from '@/lib/student-theme'

/** 通話中は映像を見やすくするため暗い面を使い、学生の表示設定で明暗差を切り替える。 */
const comfortableCall = {
  stage: '#0e131c',
  panel: '#1c2535',
  control: '#2b3548',
  pressed: '#3a465c',
  line: '#3a465c',
  answerTimeTrack: '#3a465c',
  ink: '#e8eaed',
  soft: '#bdc1c6',
  muted: '#9aa0a6',
  danger: '#c0392b',
  rec: '#e84d3d',
  recText: '#e84d3d',
  warningText: '#e69f00',
  ok: '#009e73',
  accent: '#0072b2',
  onStatus: '#fff',
  overlay: alpha('#0e131c', 0.88),
}

export const CALL_COLORS: Record<StudentThemeMode, typeof comfortableCall> = {
  comfortable: comfortableCall,
  'high-contrast': {
    stage: '#000',
    panel: '#151515',
    control: '#292929',
    pressed: '#424242',
    line: '#929292',
    answerTimeTrack: '#292929',
    ink: '#fff',
    soft: '#f5f5f5',
    muted: '#e3e3e3',
    danger: '#a72523',
    rec: '#b32635',
    recText: '#ff9ba5',
    warningText: '#ffd166',
    ok: '#70e5b0',
    accent: '#1766ac',
    onStatus: '#fff',
    overlay: '#000',
  },
}

type CallColor = keyof typeof comfortableCall
const callColors = Object.keys(comfortableCall) as CallColor[]

/** 通話画面の下で使う。単独で表示する場合は通常の配色に戻る。 */
export const CALL = Object.fromEntries(
  callColors.map((key) => [key, `var(--interview-call-${key}, ${comfortableCall[key]})`]),
) as Record<CallColor, string>

export function callColorVars(mode: StudentThemeMode) {
  return Object.fromEntries(callColors.map((key) => [`--interview-call-${key}`, CALL_COLORS[mode][key]]))
}

export const SELECTION_COLORS = {
  comfortable: {
    manualBg: '#fff8e1',
    manualBorder: '#ffe082',
    manualIcon: '#f9a825',
    manualTitle: '#f57f17',
    manualBody: '#795548',
    hintsBg: '#fffbeb',
    hintsBorder: '#fcd34d',
    hintsIcon: '#d97706',
    hintsTitle: '#92400e',
    hintsLabel: '#b45309',
    hintsBody: '#78350f',
    hintsTag: '#fef3c7',
    error: '#dc2626',
  },
  'high-contrast': {
    manualBg: STUDENT_SURFACES['high-contrast'].flagTint,
    manualBorder: STUDENT_SURFACES['high-contrast'].rule,
    manualIcon: STUDENT_SURFACES['high-contrast'].flag,
    manualTitle: STUDENT_SURFACES['high-contrast'].flag,
    manualBody: STUDENT_SURFACES['high-contrast'].ink,
    hintsBg: STUDENT_SURFACES['high-contrast'].field,
    hintsBorder: STUDENT_SURFACES['high-contrast'].rule,
    hintsIcon: STUDENT_SURFACES['high-contrast'].mark,
    hintsTitle: STUDENT_SURFACES['high-contrast'].ink,
    hintsLabel: STUDENT_SURFACES['high-contrast'].inkSoft,
    hintsBody: STUDENT_SURFACES['high-contrast'].ink,
    hintsTag: STUDENT_SURFACES['high-contrast'].markTint,
    error: STUDENT_SURFACES['high-contrast'].flag,
  },
} as const

type SummarySurface = 'light' | 'dark'

export function summaryColors(mode: StudentThemeMode, surface: SummarySurface) {
  const ui = STUDENT_SURFACES[mode]
  const dark = surface === 'dark'
  const highContrast = mode === 'high-contrast'
  const link = dark ? '#8ab4f8' : highContrast ? ui.mark : '#1d4ed8'
  const strong = highContrast ? (dark ? '#70e5b0' : '#006400') : '#34a853'

  return {
    paper: dark ? ui.nightPanel : ui.field,
    border: dark ? (highContrast ? ui.nightMuted : 'rgba(255,255,255,0.08)') : ui.ruleSoft,
    ink: dark ? ui.nightInk : ui.ink,
    soft: dark ? ui.nightSoft : ui.inkSoft,
    muted: dark ? ui.nightMuted : ui.inkFaint,
    score: dark ? link : ui.mark,
    scoreBadge: ui.mark,
    onScoreBadge: ui.field,
    link,
    progressTrack: dark ? (highContrast ? '#424242' : '#3c4043') : ui.ruleSoft,
    quote: dark ? (highContrast ? '#292929' : '#3c4043') : ui.tint,
    studentQuote: highContrast ? (dark ? '#17243b' : ui.markTint) : alpha(link, dark ? 0.12 : 0.08),
    strong,
    improvement: highContrast ? (dark ? '#ffd166' : '#754000') : '#fbbc04',
    weakCategory: dark ? '#ffd166' : ui.flag,
    suggestion: highContrast ? (dark ? '#10291c' : ui.okTint) : (dark ? '#2a3a2a' : '#f0fdf4'),
    suggestionBorder: highContrast ? strong : (dark ? '#34a85330' : '#bbf7d0'),
    suggestionInk: highContrast ? strong : (dark ? '#81c995' : '#15803d'),
    divider: dark ? (highContrast ? ui.nightMuted : 'rgba(255,255,255,0.06)') : ui.tint,
  }
}

/** アバターの描画色。イラスト自体の配色は表示設定から独立させる。 */
export const AVATAR_COLORS = {
  skin: '#e7b48c',
  skinHighlight: '#f6d2ae',
  skinShadow: '#c88f66',
  glow: '#38bdf8',
  blush: '#e8847a',
  eye: '#2b2320',
  eyeHighlight: '#fff',
  mouth: '#7a3b36',
  smile: '#8a4a42',
  male: {
    hairBase: '#2a2320', hairHilite: '#4a3c35',
    outfitBase: '#24344a', outfitHilite: '#3a5272',
    shirt: '#e8edf2', tie: '#38bdf8',
  },
  female: {
    hairBase: '#3c2420', hairHilite: '#5e3a30',
    outfitBase: '#4a2d3f', outfitHilite: '#6b4259',
    shirt: '#f2e9ec', tie: '#f0c9d6',
  },
} as const
