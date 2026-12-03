/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import { Box, Button, Chip, CssBaseline, IconButton, ListItemButton, MenuItem, ThemeProvider } from '@mui/material'
import {
  createStudentMuiTheme,
  FOCUS_COLOR_VAR,
  FOCUS_WIDTH,
  NIGHT_SURFACE_ATTR,
  STUDENT_SURFACES,
  type StudentThemeMode,
} from '@/lib/student-theme'
import { contrast } from '../fixtures/contrast'

// #2219: テーマが配るフォーカスの枠と塗りの色を、描画した MUI の部品で確かめる。
// jsdom は CSS 変数を解決しないので、枠は `outline` の値（変数のまま）と、変数の値をそれぞれ見る。
const MODES: StudentThemeMode[] = ['comfortable', 'high-contrast']
const FOCUS_OUTLINE = 'var(--ui-focus-width) solid var(--ui-focus-color)'

function renderInTheme(mode: StudentThemeMode, ui: React.ReactNode) {
  return render(
    <ThemeProvider theme={createStudentMuiTheme(mode)}>
      <CssBaseline />
      {ui}
    </ThemeProvider>,
  )
}

/**
 * 要素に当たる規則に書かれた、あるプロパティの値の一覧。
 * jsdom の getComputedStyle は、詳細度の高い入れ子の規則（`.x.Mui-focusVisible.MuiMenuItem-root`）を反映しないことがあるため、規則そのものを見る。
 */
/** jsdom が読めないセレクタ（`::-moz-focus-inner` など）は当たらないものとして扱う */
function safeMatches(el: Element, selector: string): boolean {
  try {
    return el.matches(selector)
  } catch {
    return false
  }
}

function declaredValues(el: Element, prop: string): string[] {
  return Array.from(document.styleSheets)
    .flatMap((sheet) => Array.from(sheet.cssRules))
    .filter((rule): rule is CSSStyleRule => rule instanceof CSSStyleRule && safeMatches(el, rule.selectorText))
    .map((rule) => rule.style.getPropertyValue(prop))
    .filter(Boolean)
}

/** キーボードで（Tab のあとに）フォーカスを移す。MUI はこのときだけ .Mui-focusVisible を付ける。 */
function keyboardFocus(el: HTMLElement) {
  fireEvent.keyDown(document.body, { key: 'Tab' })
  act(() => el.focus())
}

describe('学生画面のテーマのフォーカスの枠（#2219）', () => {
  it.each(MODES)('%s: MUI のボタンにキーボードでフォーカスすると、テーマの枠が付く（ButtonBase の outline: 0 に消されない）', (mode) => {
    renderInTheme(
      mode,
      <>
        <Button>明るい面のボタン</Button>
        <Box {...NIGHT_SURFACE_ATTR}>
          <IconButton aria-label="暗い面のボタン">×</IconButton>
        </Box>
      </>,
    )
    for (const name of ['明るい面のボタン', '暗い面のボタン']) {
      const button = screen.getByRole('button', { name })
      keyboardFocus(button)
      expect(button).toHaveClass('Mui-focusVisible')
      expect({ name, outline: getComputedStyle(button).outline }).toEqual({ name, outline: FOCUS_OUTLINE })
    }
  })

  it.each(MODES)('%s: 枠の色の変数は、:root では primary、暗い面の印の中では nightInk になる', (mode) => {
    renderInTheme(mode, <Box {...NIGHT_SURFACE_ATTR} data-testid="night" />)
    const primary = createStudentMuiTheme(mode).palette.primary.main
    expect(getComputedStyle(document.documentElement).getPropertyValue(FOCUS_COLOR_VAR)).toBe(primary)
    expect(getComputedStyle(screen.getByTestId('night')).getPropertyValue(FOCUS_COLOR_VAR)).toBe(STUDENT_SURFACES[mode].nightInk)
  })

  it.each(MODES)('%s: はみ出しを隠す親の中に置くリストの項目は、枠を内側に描く（外側だと切れる）', (mode) => {
    renderInTheme(
      mode,
      <>
        <ListItemButton>リストの項目</ListItemButton>
        <MenuItem>メニューの項目</MenuItem>
      </>,
    )
    for (const item of [screen.getByRole('button', { name: 'リストの項目' }), screen.getByRole('menuitem', { name: 'メニューの項目' })]) {
      keyboardFocus(item)
      expect(item).toHaveClass('Mui-focusVisible')
      expect(getComputedStyle(item).outline).toBe(FOCUS_OUTLINE)
      expect(declaredValues(item, 'outline-offset')).toContain(`-${FOCUS_WIDTH[mode]}px`)
    }
    // ふつうのボタンは外側のまま
    renderInTheme(mode, <Button>ボタン</Button>)
    const button = screen.getByRole('button', { name: 'ボタン' })
    keyboardFocus(button)
    expect(declaredValues(button, 'outline-offset')).toContain('2px')
    expect(declaredValues(button, 'outline-offset').filter((v) => v.startsWith('-'))).toEqual([])
  })
})

describe('学生画面のテーマの塗りの色（#2219）', () => {
  // 受け入れ条件「実画面で文字色と塗りを取り、計算する」に近づけるため、定義の値ではなく、描画した Chip の色で計算する
  it.each(MODES)('%s: 描画した塗りの Chip の文字は、塗りに対して 4.5:1 以上になる', (mode) => {
    const keys = ['primary', 'secondary', 'success', 'info', 'warning', 'error'] as const
    renderInTheme(
      mode,
      <>
        {keys.map((key) => (
          <Chip key={key} label={key} color={key} />
        ))}
      </>,
    )
    for (const key of keys) {
      const chip = screen.getByText(key).parentElement as HTMLElement
      const { backgroundColor, color } = getComputedStyle(chip)
      expect(backgroundColor).toMatch(/^rgb/)
      expect({ key, ok: contrast(color, backgroundColor) >= 4.5 }).toEqual({ key, ok: true })
    }
  })
})
