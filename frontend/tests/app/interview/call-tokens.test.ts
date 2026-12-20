import { CALL_COLORS, SELECTION_COLORS, summaryColors } from '@/app/interview/callTokens'
import { createStudentMuiTheme, STUDENT_SURFACES } from '@/lib/student-theme'
import { contrast } from '../../fixtures/contrast'

const mode = 'high-contrast'

describe('AI面接の高コントラスト配色', () => {
  it('企業選択の警告・企業情報・取得エラーを読める', () => {
    const colors = SELECTION_COLORS[mode]
    const ui = STUDENT_SURFACES[mode]
    for (const [ink, background] of [
      [colors.manualTitle, colors.manualBg],
      [colors.manualBody, colors.manualBg],
      [colors.hintsTitle, colors.hintsBg],
      [colors.hintsLabel, colors.hintsBg],
      [colors.hintsBody, colors.hintsBg],
      [colors.hintsTitle, colors.hintsTag],
      [colors.error, ui.field],
      [ui.field, ui.mark],
    ]) {
      expect(contrast(ink, background)).toBeGreaterThanOrEqual(4.5)
    }
  })

  it('通話中の字幕・残り時間・ボタン・警告を読める', () => {
    const colors = CALL_COLORS[mode]
    const { palette } = createStudentMuiTheme(mode)
    for (const [ink, background] of [
      [colors.ink, colors.stage],
      [colors.ink, colors.panel],
      [colors.soft, colors.panel],
      [colors.muted, colors.stage],
      [colors.muted, colors.panel],
      [colors.muted, colors.control],
      [colors.ink, colors.pressed],
      [colors.ink, colors.danger],
      [colors.ink, colors.overlay],
      [colors.ok, colors.stage],
      [colors.warningText, colors.stage],
      [colors.recText, colors.stage],
      [colors.onStatus, colors.accent],
      [colors.onStatus, colors.rec],
      [colors.onStatus, colors.danger],
      [colors.onStatus, palette.warning.dark],
    ]) {
      expect(contrast(ink, background)).toBeGreaterThanOrEqual(4.5)
    }
    expect(contrast(colors.line, colors.panel)).toBeGreaterThanOrEqual(3)
  })

  it.each(['ok', 'warningText', 'recText'] as const)('回答時間バーの %s と下地を区別できる', (fill) => {
    const colors = CALL_COLORS[mode]
    expect(contrast(colors[fill], colors.answerTimeTrack)).toBeGreaterThanOrEqual(3)
  })

  it.each(['light', 'dark'] as const)('%s: 要約・根拠発言・言い換え・点数を読める', (surface) => {
    const colors = summaryColors(mode, surface)
    for (const [ink, background] of [
      [colors.ink, colors.paper],
      [colors.soft, colors.paper],
      [colors.muted, colors.paper],
      [colors.score, colors.paper],
      [colors.onScoreBadge, colors.scoreBadge],
      [colors.link, colors.paper],
      [colors.soft, colors.quote],
      [colors.soft, colors.studentQuote],
      [colors.strong, colors.paper],
      [colors.improvement, colors.paper],
      [colors.weakCategory, colors.paper],
      [colors.suggestionInk, colors.suggestion],
      [colors.muted, colors.suggestion],
    ]) {
      expect(contrast(ink, background)).toBeGreaterThanOrEqual(4.5)
    }
  })
})
