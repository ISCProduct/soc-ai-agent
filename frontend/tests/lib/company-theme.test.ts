import { createCompanyMuiTheme } from '@/lib/company/theme'
import { COMPANY_COLORS, COMPANY_COLORS_HIGH_CONTRAST } from '@/lib/design-tokens'
import { contrast } from '../fixtures/contrast'

// 値の正本は Figma 変数「856 テーマ」の「企業・標準」「企業・高コントラスト」（SOCAIAGENT-982）。
// 色を変えるときは Figma と揃えてからここを直す。
describe('企業ポータルの配色トークン（案C）', () => {
  it('標準の値が Figma 変数と一致する', () => {
    expect(COMPANY_COLORS).toEqual({
      ground: '#FFFFFF',
      ink: '#1A1A1A',
      inkSub: '#4A4A4A',
      cell: '#F2F4F8',
      frame: '#1A1A1A',
      rule: '#BDBDBD',
      primary: '#23407A',
      onPrimary: '#FFFFFF',
      alert: '#B8322A',
      destructive: '#8E1F1A',
      skeleton: '#E6E8EC',
      focus: '#23407A',
    })
  })

  it('高コントラストの値が Figma 変数と一致する', () => {
    expect(COMPANY_COLORS_HIGH_CONTRAST).toEqual({
      ground: '#FFFFFF',
      ink: '#000000',
      inkSub: '#1A1A1A',
      cell: '#FFFFFF',
      frame: '#000000',
      rule: '#595959',
      primary: '#0F2A5C',
      onPrimary: '#FFFFFF',
      alert: '#8A1C14',
      destructive: '#6E1410',
      skeleton: '#BDBDBD',
      focus: '#000000',
    })
  })

  describe.each([
    ['標準', COMPANY_COLORS],
    ['高コントラスト', COMPANY_COLORS_HIGH_CONTRAST],
  ] as const)('%s のコントラスト比（WCAG AA）', (_, c) => {
    it.each(['ink', 'inkSub', 'primary', 'alert', 'destructive'] as const)(
      '%s は地と見出しのマスの上で 4.5:1 以上',
      (key) => {
        expect(contrast(c[key], c.ground)).toBeGreaterThanOrEqual(4.5)
        expect(contrast(c[key], c.cell)).toBeGreaterThanOrEqual(4.5)
      },
    )

    it.each(['primary', 'alert', 'destructive'] as const)('塗りの %s の上の文字は 4.5:1 以上', (key) => {
      expect(contrast(c.onPrimary, c[key])).toBeGreaterThanOrEqual(4.5)
    })

    it('枠とフォーカスは地の上で 3:1 以上', () => {
      expect(contrast(c.frame, c.ground)).toBeGreaterThanOrEqual(3)
      expect(contrast(c.focus, c.ground)).toBeGreaterThanOrEqual(3)
    })
  })

  it('高コントラストでは区切りも地の上で 3:1 以上', () => {
    expect(contrast(COMPANY_COLORS_HIGH_CONTRAST.rule, COMPANY_COLORS_HIGH_CONTRAST.ground)).toBeGreaterThanOrEqual(3)
  })
})

describe('company-theme', () => {
  it('標準は白地・墨の本文・藍の主操作・朱の注意と失敗にする', () => {
    const theme = createCompanyMuiTheme()
    const { palette } = theme
    expect(palette.background.default).toBe('#FFFFFF')
    expect(palette.background.paper).toBe('#FFFFFF')
    expect(palette.text.primary).toBe('#1A1A1A')
    expect(palette.text.secondary).toBe('#4A4A4A')
    expect(palette.primary.main).toBe('#23407A')
    expect(palette.primary.contrastText).toBe('#FFFFFF')
    expect(palette.error.main).toBe('#B8322A')
    expect(palette.warning.main).toBe('#B8322A')
    expect(palette.divider).toBe('#BDBDBD')
    expect(theme.shape.borderRadius).toBe(4)
  })

  it('MUI 既定の紫・緑・水色を出さず、secondary・success・info も藍にする', () => {
    const { palette } = createCompanyMuiTheme()
    for (const color of [palette.secondary, palette.success, palette.info]) {
      expect(color.main).toBe('#23407A')
    }
  })

  it('高コントラストは黒の文字・濃い藍の主操作・濃い区切りにする', () => {
    const { palette } = createCompanyMuiTheme('high-contrast')
    expect(palette.text.primary).toBe('#000000')
    expect(palette.primary.main).toBe('#0F2A5C')
    expect(palette.divider).toBe('#595959')
    expect(palette.background.default).toBe('#FFFFFF')
  })

  it.each(['comfortable', 'high-contrast'] as const)(
    '%s の文字・操作色が白地で必要なコントラスト比を満たす',
    (mode) => {
      const { palette } = createCompanyMuiTheme(mode)
      const surface = palette.background.paper

      expect(contrast(palette.text.primary, surface)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(palette.text.secondary, surface)).toBeGreaterThanOrEqual(4.5)

      for (const color of [palette.primary, palette.secondary, palette.error, palette.warning, palette.success, palette.info]) {
        expect(contrast(color.main, surface)).toBeGreaterThanOrEqual(4.5)
        expect(contrast(color.contrastText, color.main)).toBeGreaterThanOrEqual(4.5)
        expect(contrast(color.contrastText, color.dark)).toBeGreaterThanOrEqual(4.5)
      }
    },
  )
})
