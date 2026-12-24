import { createTheme } from '@mui/material/styles'
import { COMPANY_COLORS, COMPANY_COLORS_HIGH_CONTRAST, FONT_STACK_PROPORTIONAL } from '../design-tokens'
import { FOCUS_WIDTH, type StudentThemeMode } from '../student-theme'

/**
 * 企業ポータルのテーマ。
 *
 * 案C の配色（白地・墨・藍＝主操作・朱＝止まっている/失敗）。採用担当者が
 * 「次に何をするか」を読むための密度にし、角丸は業務画面として 4px に抑える。
 *
 * secondary・success・info も藍にして MUI 既定の紫・緑・水色を出さない。
 * warning と error はどちらも朱で、見分けは文字とアイコンで付ける。
 */
export function createCompanyMuiTheme(mode: StudentThemeMode = 'comfortable') {
  const highContrast = mode === 'high-contrast'
  const colors = highContrast ? COMPANY_COLORS_HIGH_CONTRAST : COMPANY_COLORS
  const focusWidth = FOCUS_WIDTH[mode]
  const accent = { main: colors.primary, contrastText: colors.onPrimary }
  const alert = { main: colors.alert, contrastText: colors.onPrimary }
  const focusRing = { outline: `${focusWidth}px solid ${colors.focus}`, outlineOffset: 2 }

  return createTheme({
    palette: {
      mode: 'light',
      primary: accent,
      secondary: accent,
      success: accent,
      info: accent,
      error: alert,
      warning: alert,
      background: { default: colors.ground, paper: colors.ground },
      text: { primary: colors.ink, secondary: colors.inkSub },
      divider: colors.rule,
    },
    typography: {
      fontFamily: FONT_STACK_PROPORTIONAL,
      fontSize: 16,
      body1: { fontSize: '1rem', lineHeight: 1.6 },
      body2: { fontSize: '1rem', lineHeight: 1.6 },
      caption: { fontSize: '0.875rem', lineHeight: 1.5 },
      button: { textTransform: 'none', fontWeight: 700 },
      h4: { fontSize: '1.75rem', fontWeight: 700, letterSpacing: '-0.01em' },
      h6: { fontSize: '1.125rem', fontWeight: 700 },
    },
    shape: { borderRadius: 4 },
    components: {
      MuiPaper: {
        defaultProps: { elevation: 0 },
        styleOverrides: { root: { backgroundImage: 'none' } },
      },
      MuiButton: {
        defaultProps: { disableElevation: true },
        styleOverrides: {
          root: { minHeight: 44, whiteSpace: 'nowrap', flexShrink: 0 },
          sizeSmall: { minHeight: 36 },
          ...(highContrast && { outlined: { '&:not(.Mui-disabled)': { borderColor: 'currentColor' } } }),
        },
      },
      ...(highContrast && {
        MuiButtonBase: {
          styleOverrides: {
            root: {
              // ButtonBase のリセットで消えるフォーカス枠を表示する。
              '&.Mui-focusVisible': {
                ...focusRing,
                '&.MuiMenuItem-root, &.MuiListItemButton-root, &.MuiTab-root, &.MuiCardActionArea-root': {
                  outlineOffset: -focusWidth,
                },
              },
            },
          },
        },
        MuiOutlinedInput: {
          styleOverrides: {
            root: {
              '&:not(.Mui-focused, .Mui-error, .Mui-disabled) .MuiOutlinedInput-notchedOutline': {
                borderColor: colors.rule,
              },
            },
          },
        },
        MuiCard: {
          styleOverrides: { root: { border: `1px solid ${colors.rule}` } },
        },
        MuiChip: {
          styleOverrides: { outlined: { '&:not(.Mui-disabled)': { borderColor: 'currentColor' } } },
        },
      }),
      MuiTable: {
        styleOverrides: { root: { minWidth: 640 } },
      },
      MuiTableCell: {
        styleOverrides: {
          root: {
            fontSize: '1rem',
            color: colors.ink,
            borderBottomColor: colors.rule,
            whiteSpace: 'nowrap',
          },
          head: {
            fontWeight: 700,
            fontSize: '0.875rem',
            color: colors.ink,
            backgroundColor: colors.cell,
            borderBottom: `1px solid ${colors.rule}`,
          },
          sizeSmall: { paddingTop: 12, paddingBottom: 12 },
        },
      },
      MuiCssBaseline: {
        styleOverrides: {
          body: { fontFamily: FONT_STACK_PROPORTIONAL, backgroundColor: colors.ground },
          '*:focus-visible': focusRing,
          ...(highContrast && { '.auth-link': { color: colors.primary } }),
        },
      },
    },
  })
}
