import { createTheme } from '@mui/material/styles'
import { COMPANY_COLORS, COMPANY_HIGH_CONTRAST_COLORS, FONT_STACK_PROPORTIONAL } from '../design-tokens'
import { FOCUS_WIDTH, type StudentThemeMode } from '../student-theme'

/**
 * 企業ポータルのテーマ。
 *
 * 学生画面の青でも管理画面の藍でもない。採用担当者が「次に何をするか」を
 * 読むための密度にし、角丸は業務画面として 4px に抑える。
 */
export function createCompanyMuiTheme(mode: StudentThemeMode = 'comfortable') {
  const highContrast = mode === 'high-contrast'
  const colors = highContrast ? COMPANY_HIGH_CONTRAST_COLORS : COMPANY_COLORS
  const focusWidth = FOCUS_WIDTH[mode]
  const focusRing = { outline: `${focusWidth}px solid ${colors.forest}`, outlineOffset: 2 }

  return createTheme({
    palette: {
      mode: 'light',
      primary: { main: colors.forest, contrastText: '#FFFFFF' },
      secondary: { main: colors.amber, contrastText: '#FFFFFF' },
      error: { main: colors.seal, contrastText: '#FFFFFF' },
      warning: { main: colors.amber, contrastText: '#FFFFFF' },
      success: { main: colors.forest, contrastText: '#FFFFFF' },
      ...(highContrast && { info: { main: COMPANY_HIGH_CONTRAST_COLORS.info, contrastText: '#FFFFFF' } }),
      background: { default: colors.ground, paper: colors.paper },
      text: { primary: colors.ink, secondary: colors.muted },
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
            backgroundColor: colors.ground,
            borderBottom: `1px solid ${colors.rule}`,
          },
          sizeSmall: { paddingTop: 12, paddingBottom: 12 },
        },
      },
      MuiCssBaseline: {
        styleOverrides: {
          body: { fontFamily: FONT_STACK_PROPORTIONAL, backgroundColor: colors.ground },
          '*:focus-visible': focusRing,
          ...(highContrast && { '.auth-link': { color: colors.forest } }),
        },
      },
    },
  })
}
