import { createCompanyMuiTheme } from '@/lib/company/theme'
import { contrast } from '../fixtures/contrast'

describe('company-theme', () => {
  it('学生の青とも管理画面の藍とも違う緑を主操作にする', () => {
    const theme = createCompanyMuiTheme()
    expect(theme.palette.primary.main.toUpperCase()).toBe('#1F5136')
    expect(theme.palette.error.main.toUpperCase()).toBe('#A4303F')
    expect(theme.palette.background.default.toUpperCase()).toBe('#F4F3EF')
    expect(theme.shape.borderRadius).toBe(4)
  })

  it('高コントラストの文字・操作色と罫線が白地で必要なコントラスト比を満たす', () => {
    const { palette } = createCompanyMuiTheme('high-contrast')
    const surface = palette.background.paper

    expect(contrast(palette.text.primary, surface)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(palette.text.secondary, surface)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(palette.divider, surface)).toBeGreaterThanOrEqual(3)

    for (const color of [palette.primary, palette.secondary, palette.error, palette.warning, palette.success, palette.info]) {
      expect(contrast(color.main, surface)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(color.contrastText, color.main)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(color.contrastText, color.dark)).toBeGreaterThanOrEqual(4.5)
    }
  })
})
