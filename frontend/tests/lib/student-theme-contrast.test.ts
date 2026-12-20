import {
  createStudentMuiTheme,
  FOCUS_COLOR_VAR,
  FOCUS_WIDTH,
  NIGHT_SURFACE_SELECTOR,
  SCHEDULE_STAGE_COLORS,
  SCHEDULE_STAGE_TEXT,
  SCHEDULE_STAGES,
  STUDENT_SURFACES,
  scheduleStageVar,
  type ScheduleStage,
  type StudentThemeMode,
} from '@/lib/student-theme'
import { focusRingSx, scheduleStageColor, UI } from '@/lib/design/tokens'
import { CALL_COLORS } from '@/app/interview/callTokens'
import { contrast, luminance, parseColor } from '../fixtures/contrast'

// #2219: 文字は 4.5:1、枠・フォーカスは 3:1（WCAG 2.x の 1.4.3 / 1.4.11）。色を変えたときに再発しないよう、
// 定義の値から比を計算して固定する。
const MODES: StudentThemeMode[] = ['comfortable', 'high-contrast']

function baseline(mode: StudentThemeMode): Record<string, Record<string, string>> {
  return createStudentMuiTheme(mode).components?.MuiCssBaseline?.styleOverrides as Record<string, Record<string, string>>
}

describe('学生画面の色のコントラスト（#2219）', () => {
  it.each(MODES)('%s: 塗りの部品（Chip など）の文字は、塗りに対して 4.5:1 以上になる', (mode) => {
    const { palette } = createStudentMuiTheme(mode)
    // info は MUI の既定（#0288d1）。既定のままだと success・info に白文字が載り、3.42:1・3.86:1 だった。
    for (const key of ['primary', 'secondary', 'success', 'info', 'warning', 'error'] as const) {
      const ratio = contrast(palette[key].contrastText, palette[key].main)
      expect({ key, ok: ratio >= 4.5 }).toEqual({ key, ok: true })
    }
  })

  it.each(MODES)('%s: 塗りのボタンのホバー中（塗りが dark に変わる）も、文字は 4.5:1 以上を保つ', (mode) => {
    const { palette } = createStudentMuiTheme(mode)
    // MUI の既定の dark（main を 30% 暗くした色）だと、黒文字の塗りではホバー中に 2.68〜4.35:1 まで下がっていた（#2219 のレビュー）
    for (const key of ['primary', 'secondary', 'success', 'info', 'warning', 'error'] as const) {
      const ratio = contrast(palette[key].contrastText, palette[key].dark)
      expect({ key, ok: ratio >= 4.5 }).toEqual({ key, ok: true })
      // ホバー中は、今までどおり main より暗く（明るさが低く）なる
      if (palette[key].main !== '#000000') {
        expect({ key, darker: luminance(parseColor(palette[key].dark)) < luminance(parseColor(palette[key].main)) }).toEqual({ key, darker: true })
      }
    }
  })

  it.each(MODES)('%s: 予定の段階の札と帯（6種）の白文字は、塗りに対して 4.5:1 以上になる', (mode) => {
    for (const stage of SCHEDULE_STAGES) {
      const ratio = contrast(SCHEDULE_STAGE_TEXT, SCHEDULE_STAGE_COLORS[mode][stage])
      expect({ stage, ok: ratio >= 4.5 }).toEqual({ stage, ok: true })
    }
  })

  it('段階の色は表示設定ごとに CSS 変数で配り、画面はその変数を使う（高コントラストに追従する）', () => {
    for (const mode of MODES) {
      const vars = baseline(mode)[':root']
      // 段階と色の対応を入れ替えても通らないよう、段階ごとに自分の変数を見る
      for (const stage of SCHEDULE_STAGES) {
        expect({ stage, color: vars[scheduleStageVar(stage)] }).toEqual({ stage, color: SCHEDULE_STAGE_COLORS[mode][stage] })
      }
    }
    SCHEDULE_STAGES.forEach((stage, i) => {
      expect(scheduleStageColor(stage)).toBe(`var(--ui-stage-${i}, ${SCHEDULE_STAGE_COLORS.comfortable[stage]})`)
    })
  })

  it('型にない段階の名前が来ても、「その他」の変数を返す（--ui-stage--1 にしない）', () => {
    expect(scheduleStageVar('一次面接' as ScheduleStage)).toBe(scheduleStageVar('その他'))
  })

  // field の地は tests/lib/student-theme.test.ts（本文に使う文字色）で確かめている
  it.each(MODES)('%s: 薄い補助文字（inkFaint）は paper・tint の地でも 4.5:1 以上になる', (mode) => {
    const s = STUDENT_SURFACES[mode]
    for (const bg of ['paper', 'tint'] as const) {
      expect({ bg, ok: contrast(s.inkFaint, s[bg]) >= 4.5 }).toEqual({ bg, ok: true })
    }
  })

  it.each(MODES)('%s: チャットの終了確認の見出しの色（flag）は白地で 4.5:1 以上になる', (mode) => {
    expect(contrast(STUDENT_SURFACES[mode].flag, '#ffffff')).toBeGreaterThanOrEqual(4.5)
  })

  it.each(MODES)('%s: 差分と評価の文字色は対応する背景で 4.5:1 以上になる', (mode) => {
    const s = STUDENT_SURFACES[mode]
    expect(contrast(s.successInk, s.okTint)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(s.errorInk, s.errorTint)).toBeGreaterThanOrEqual(4.5)
    for (const ink of [s.successInk, s.errorInk, s.violetInk]) {
      expect(contrast(ink, s.field)).toBeGreaterThanOrEqual(4.5)
      expect(contrast(ink, s.tint)).toBeGreaterThanOrEqual(4.5)
    }
  })

  it.each(MODES)('%s: 暗い面のフォーカスの枠の色（nightInk）は、暗い面のどの地でも 3:1 以上になる', (mode) => {
    const s = STUDENT_SURFACES[mode]
    // 枠の色は CSS 変数で、:root では primary、暗い面の中では nightInk に差し替える。
    // （既定の primary は暗い面の nightPanel 上で 2.62:1 しかないため、暗い面では差し替えが要る）
    expect(baseline(mode)[':root'][FOCUS_COLOR_VAR]).toBe(createStudentMuiTheme(mode).palette.primary.main)
    const nightInk = baseline(mode)[NIGHT_SURFACE_SELECTOR][FOCUS_COLOR_VAR]
    expect(nightInk).toBe(s.nightInk)
    for (const bg of [s.nightBg, s.nightStage, s.nightPanel]) {
      expect(contrast(nightInk, bg)).toBeGreaterThanOrEqual(3)
    }
    // 面接中の画面の地（callTokens）。枠はボタンの外側（outlineOffset）に出るので、地と面の両方で確かめる
    const { stage, panel, control } = CALL_COLORS[mode]
    for (const bg of [stage, panel, control]) {
      expect(contrast(nightInk, bg)).toBeGreaterThanOrEqual(3)
    }
  })

  it('フォーカスの枠の太さを表示設定ごとに CSS 変数で配り（高コントラストで 3px）、個別の枠の関数もその変数を返す', () => {
    expect(baseline('comfortable')[':root']['--ui-focus-width']).toBe('2px')
    expect(baseline('high-contrast')[':root']['--ui-focus-width']).toBe(`${FOCUS_WIDTH['high-contrast']}px`)
    expect(FOCUS_WIDTH['high-contrast']).toBe(3)
    // 描画した要素での確かめは tests/components/student-theme-focus.test.tsx
    expect(focusRingSx()).toEqual({ outline: `var(--ui-focus-width, 2px) solid var(--ui-focus-color, ${UI.mark})`, outlineOffset: 2 })
  })
})
