import { createTheme } from '@mui/material/styles'
import { BODY_FONT_SIZE, FONT_STACK_PROPORTIONAL } from './design-tokens'

export const STUDENT_THEME_STORAGE_KEY = 'student-theme-mode'

export type StudentThemeMode = 'comfortable' | 'high-contrast'

export const STUDENT_THEME_LABELS: Record<StudentThemeMode, string> = {
  comfortable: '見やすい表示（推奨）',
  'high-contrast': '高コントラスト（色弱・弱視向け）',
}

// BIZ UDPGothic は学校配布物・自治体文書で使われるユニバーサルデザイン書体。
// 利用者（専門学校生）が日頃目にしている字面で、判別性も高い。
// 定義は design-tokens に一本化してある（企業ポータルも同じ書体を使うため）。
const FONT_FAMILY = FONT_STACK_PROPORTIONAL

/** 押せる範囲の最小の大きさ（px）。縦横ともこれ以上にする（#2214、資料 08章）。 */
export const TOUCH_TARGET_MIN = 44

/** Checkbox・Radio のアイコンの大きさ（px。MUI の既定）。 */
const CHECK_CONTROL_ICON = 24

/** Checkbox・Radio の余白（px）。アイコンと合わせて TOUCH_TARGET_MIN にする。 */
export const CHECK_CONTROL_PADDING = (TOUCH_TARGET_MIN - CHECK_CONTROL_ICON) / 2

/** info の塗り（MUI の既定の色）と、黒文字で 4.5:1 を保つホバー中の色。 */
const INFO_MAIN = '#0288d1'
const INFO_DARK = '#0183ca'

/** パターン3 既定: Wong に近い色覚セーフ青 */
export const COMFORTABLE_PRIMARY = '#0072B2'

const COMFORTABLE = {
  primary: COMFORTABLE_PRIMARY,
  success: '#009E73',
  warning: '#E69F00',
  error: '#000000',
  // 黒文字の塗り（success・warning）のホバー中の色。createStudentMuiTheme の palette の dark を参照。
  successDark: '#008e67',
  warningDark: '#b87f00',
  background: '#f4f7fb',
  paper: '#ffffff',
}

/** パターン5: 高コントラスト */
const HIGH_CONTRAST = {
  primary: '#0B3D91',
  success: '#006400',
  // 白文字で 5.38:1。以前の #B36B00 は白文字 4.18:1 で黒文字に切り替わり、ホバー中（暗くした塗り）に 2.70:1 まで下がっていた（#2219 のレビュー）。
  warning: '#9A5C00',
  error: '#8B0000',
  // 白文字の塗りはホバーで暗くなるほど比が上がるので、MUI の既定（main を 30% 暗くした色）のままでよい。
  successDark: undefined,
  warningDark: undefined,
  background: '#ffffff',
  paper: '#ffffff',
}

/**
 * 学生画面の地・面・文字・罫線（#1572）。ここが唯一の出どころ。
 * lib/design/tokens.ts の UI はこの値を CSS 変数経由で参照するので、
 * テーマを経由しない画面（直書きしていた /interview /es-rewrite /results）も
 * 高コントラストへ追従する（#1571）。
 */
export type StudentSurface = {
  paper: string
  field: string
  tint: string
  ink: string
  inkSoft: string
  inkFaint: string
  rule: string
  ruleSoft: string
  mark: string
  sidebarIcon: string
  flag: string
  /** 明るい面に載せる状態・分類の文字色。 */
  successInk: string
  errorInk: string
  violetInk: string
  /** 色面。Figma（履歴書レビュー改善案）の mark-tint / flag-tint / ok-tint。文字色ではなく背景にだけ使う。 */
  markTint: string
  flagTint: string
  okTint: string
  errorTint: string
  /** 面接の暗い画面（ロビー・面接中・レポート）の地・面・文字。 */
  nightBg: string
  nightStage: string
  nightPanel: string
  nightInk: string
  nightSoft: string
  nightMuted: string
}

export const STUDENT_SURFACES: Record<StudentThemeMode, StudentSurface> = {
  comfortable: {
    paper: COMFORTABLE.background,
    field: COMFORTABLE.paper,
    tint: '#f1f5f9',
    ink: '#0f172a',
    inkSoft: '#475569',
    // 旧 #94a3b8 は白地で 2.6:1 しかなく本文に使えない。#64748b も paper で 4.43:1・tint で 4.34:1 と
    // わずかに届かなかった（#2219）。field・paper・tint のどれの上でも 4.5:1 を満たす #5f6b7f にした
    // （tint で 4.92:1）。比は tests/lib/student-theme-contrast.test.ts で固定している。
    inkFaint: '#5f6b7f',
    rule: '#d0d7de',
    ruleSoft: '#e2e8f0',
    mark: COMFORTABLE.primary,
    sidebarIcon: '#1f5f8b',
    flag: '#B44A00',
    successInk: '#166534',
    errorInk: '#991b1b',
    violetInk: '#6d28d9',
    markTint: '#e6f1f8',
    flagTint: '#fbefe6',
    okTint: '#e3f4ee',
    errorTint: '#fee2e2',
    nightBg: '#221610',
    // Stitchデザイン案のダークテーマ(Material 3の surface-dim/background相当)に合わせた(#2D化)
    nightStage: '#0f131d',
    nightPanel: '#2d2e31',
    nightInk: '#e8eaed',
    nightSoft: '#bdc1c6',
    nightMuted: '#9aa0a6',
  },
  'high-contrast': {
    paper: HIGH_CONTRAST.background,
    field: HIGH_CONTRAST.paper,
    tint: '#f0f0f0',
    ink: '#000000',
    inkSoft: '#1a1a1a',
    inkFaint: '#333333',
    rule: '#000000',
    ruleSoft: '#4d4d4d',
    mark: HIGH_CONTRAST.primary,
    sidebarIcon: HIGH_CONTRAST.primary,
    flag: HIGH_CONTRAST.error,
    successInk: HIGH_CONTRAST.success,
    errorInk: HIGH_CONTRAST.error,
    violetInk: '#450d88',
    markTint: '#f0f0f0',
    flagTint: '#f0f0f0',
    okTint: '#f0f0f0',
    errorTint: '#f0f0f0',
    nightBg: '#000000',
    nightStage: '#000000',
    nightPanel: '#000000',
    nightInk: '#ffffff',
    nightSoft: '#ffffff',
    nightMuted: '#ffffff',
  },
}

/** ESリライトの通常表示で使う、STAR項目ごとの背景と左罫線の元色。 */
export const ES_STAR_ACCENTS = {
  situation: '#3b82f6',
  task: '#8b5cf6',
  action: COMFORTABLE_PRIMARY,
  result: '#10b981',
} as const

/**
 * 選考の段階の色（#2219）。予定画面の札とカレンダーの帯の塗りで、文字は白を載せる。
 * 白文字で 4.5:1 以上になる濃さにしてある（2次面接 #0288d1・最終面接 #e65100・内定 #388e3c は届いていなかった）。
 * 高コントラストの表示では、さらに濃い色にする。比は tests/lib/student-theme-contrast.test.ts で固定している。
 */
export const SCHEDULE_STAGES = ['書類選考', '1次面接', '2次面接', '最終面接', '内定', 'その他'] as const
export type ScheduleStage = (typeof SCHEDULE_STAGES)[number]

export const SCHEDULE_STAGE_COLORS: Record<StudentThemeMode, Record<ScheduleStage, string>> = {
  comfortable: {
    書類選考: '#9c27b0',
    '1次面接': '#1976d2',
    '2次面接': '#01579b',
    最終面接: '#bf360c',
    内定: '#2e7d32',
    その他: '#757575',
  },
  'high-contrast': {
    書類選考: '#6a1b9a',
    '1次面接': '#0d47a1',
    '2次面接': '#005a70',
    最終面接: '#8a2c00',
    内定: '#1b5e20',
    その他: '#424242',
  },
}

/** 段階の札・帯に載せる文字の色。 */
export const SCHEDULE_STAGE_TEXT = '#ffffff'

/** 段階の色の CSS 変数名。テーマ（:root）が表示設定に応じて差し替える。 */
export function scheduleStageVar(stage: ScheduleStage): string {
  // 型にない文字列が来ても --ui-stage--1 にならないよう、「その他」の番号に寄せる
  const i = SCHEDULE_STAGES.indexOf(stage)
  return `--ui-stage-${i >= 0 ? i : SCHEDULE_STAGES.indexOf('その他')}`
}

/**
 * フォーカスの枠の太さ（px）。高コントラストでは太くする。
 * 個別の部品で枠を書くときも、固定値ではなく CSS 変数（FOCUS_WIDTH_VAR）を使い、表示設定に追従させる（#2219）。
 */
export const FOCUS_WIDTH: Record<StudentThemeMode, number> = { comfortable: 2, 'high-contrast': 3 }
export const FOCUS_WIDTH_VAR = '--ui-focus-width'
/**
 * フォーカスの枠の色の CSS 変数名。:root では primary、暗い面（NIGHT_SURFACE_SELECTOR）の中では nightInk に差し替える。
 * 変数は継承されるので、暗い面の中のどの部品でも、ポータルの外側でも、同じ規則で色が決まる（#2219）。
 */
export const FOCUS_COLOR_VAR = '--ui-focus-color'

/**
 * 暗い面（面接中の画面・カメラの枠など）に付ける印。この中では、フォーカスの枠を明るい色（nightInk）にする。
 * primary の青は暗い面の上で 3:1 に届かない（nightPanel 上で 2.62:1）ため（#2219）。
 */
export const NIGHT_SURFACE_ATTR = { 'data-surface': 'night' } as const
/** NIGHT_SURFACE_ATTR を付けた要素を選ぶセレクタ。 */
export const NIGHT_SURFACE_SELECTOR = '[data-surface="night"]'

/** テーマが配るフォーカスの枠。太さと色は CSS 変数なので、表示設定と暗い面に追従する。 */
const FOCUS_OUTLINE = `var(${FOCUS_WIDTH_VAR}) solid var(${FOCUS_COLOR_VAR})`

/** UI トークンが参照する CSS 変数名。 */
export function surfaceVar(key: keyof StudentSurface): string {
  return `--ui-${key.replace(/[A-Z]/g, (c) => '-' + c.toLowerCase())}`
}

function surfaceCssVars(mode: StudentThemeMode): Record<string, string> {
  return {
    ...Object.fromEntries(
      Object.entries(STUDENT_SURFACES[mode]).map(([k, v]) => [surfaceVar(k as keyof StudentSurface), v]),
    ),
    ...Object.fromEntries(SCHEDULE_STAGES.map((stage) => [scheduleStageVar(stage), SCHEDULE_STAGE_COLORS[mode][stage]])),
    [FOCUS_WIDTH_VAR]: `${FOCUS_WIDTH[mode]}px`,
  }
}

export function isStudentThemeMode(value: string | null | undefined): value is StudentThemeMode {
  return value === 'comfortable' || value === 'high-contrast'
}

export function readStudentThemeMode(storage?: Pick<Storage, 'getItem'> | null): StudentThemeMode {
  const raw = storage?.getItem(STUDENT_THEME_STORAGE_KEY)
  return isStudentThemeMode(raw) ? raw : 'comfortable'
}

export function writeStudentThemeMode(
  mode: StudentThemeMode,
  storage?: Pick<Storage, 'setItem'> | null,
): void {
  storage?.setItem(STUDENT_THEME_STORAGE_KEY, mode)
}

export function createStudentMuiTheme(mode: StudentThemeMode) {
  const p = mode === 'high-contrast' ? HIGH_CONTRAST : COMFORTABLE

  return createTheme({
    palette: {
      mode: 'light',
      // 塗りの部品（Chip・Button など）の文字色を、塗りとの比が 4.5:1 以上になる側に選ばせる（#2219）。
      // MUI の既定は 3 で、success #009E73（白文字 3.42:1）や info #0288d1（同 3.86:1）にも白文字を載せていた。
      contrastThreshold: 4.5,
      // contained の Button は、ホバー中に塗りを dark に変え、文字は contrastText のまま。MUI の既定の dark
      // （main を 30% 暗くした色）だと、黒文字の塗りではホバー中に 4.5:1 を割る（#2219 のレビュー）。
      // 黒文字の塗りは、4.5:1 を保てるところまで暗くした色を dark に明示する。
      primary: { main: p.primary },
      secondary: { main: p.warning, ...(p.warningDark && { dark: p.warningDark }) },
      success: { main: p.success, ...(p.successDark && { dark: p.successDark }) },
      warning: { main: p.warning, ...(p.warningDark && { dark: p.warningDark }) },
      error: { main: p.error },
      // info は MUI の既定の色のまま（黒文字で 4.95:1）。暗くできる幅が小さいので、ホバー中は 3% だけ暗くする（4.66:1）。
      info: { main: INFO_MAIN, dark: INFO_DARK },
      background: { default: p.background, paper: p.paper },
      text: { primary: '#111111', secondary: '#333333' },
    },
    typography: {
      fontFamily: FONT_FAMILY,
      // #1572: 本文の既定サイズ。以前は MUI 既定の14pxのままだった。
      // fontSize だけでなく body1/body2 も明示し、計算係数のズレで意図せず
      // ぶれないようにする（企業ポータル側 lib/company/theme.ts と同じ考え方）。
      fontSize: BODY_FONT_SIZE,
      body1: { fontSize: '1rem', lineHeight: 1.6 },
      body2: { fontSize: '1rem', lineHeight: 1.6 },
      caption: { fontSize: '0.875rem', lineHeight: 1.5 },
      h4: { fontSize: '1.75rem', fontWeight: 700, letterSpacing: '-0.01em' },
      h5: { fontSize: '1.375rem', fontWeight: 700 },
      h6: { fontSize: '1.125rem', fontWeight: 700 },
      // fontSize(14→16)はMUI内部の係数(coef = fontSize/14)としても働き、
      // 明示していない variant 全てを約1.143倍にする（レビュー指摘）。
      // h4-h6・body・caption は上で意図的に決めた値だが、それ以外の
      // 既存画面で使われている variant（h1-h3, subtitle1/2, button, overline）
      // まで意図せず拡大・縮小させないよう、MUI既定値(coef=1相当)に固定する。
      h1: { fontSize: '6rem' },
      h2: { fontSize: '3.75rem' },
      h3: { fontSize: '3rem' },
      subtitle1: { fontSize: '1rem' },
      subtitle2: { fontSize: '0.875rem' },
      button: { fontSize: '0.875rem' },
      overline: { fontSize: '0.75rem' },
    },
    shape: { borderRadius: mode === 'high-contrast' ? 4 : 12 },
    components: {
      MuiCssBaseline: {
        styleOverrides: {
          ':root': { ...surfaceCssVars(mode), [FOCUS_COLOR_VAR]: p.primary },
          [NIGHT_SURFACE_SELECTOR]: { [FOCUS_COLOR_VAR]: STUDENT_SURFACES[mode].nightInk },
          body: { fontFamily: FONT_FAMILY },
          '*:focus-visible': { outline: FOCUS_OUTLINE, outlineOffset: 2 },
        },
      },
      // MUI のボタン類（ButtonBase）は自分で `outline: 0` を持ち、上の `*:focus-visible` と詳細度が同じで後から入るため、
      // 枠が消える（#2219 のレビュー。暗い面のカメラ・マイクのボタンも枠が出ていなかった）。
      // ButtonBase がキーボードのフォーカスで付ける .Mui-focusVisible に、同じ枠を直接付ける。
      MuiButtonBase: {
        styleOverrides: {
          root: {
            '&.Mui-focusVisible': {
              outline: FOCUS_OUTLINE,
              outlineOffset: 2,
              // メニュー・リスト・タブ・カードの項目は、はみ出しを隠す親（Menu の Paper・Tabs のスクロール枠・
              // 面接履歴カードの overflow:hidden）や画面端の下部ナビでは、枠を内側に描く。
              // MuiMenuItem などの側で上書きすると、ButtonBase のこの規則が後に入って負けるので、ここに書く。
              '&.MuiMenuItem-root, &.MuiListItemButton-root, &.MuiTab-root, &.MuiCardActionArea-root, &.MuiBottomNavigationAction-root': {
                outlineOffset: -FOCUS_WIDTH[mode],
              },
            },
          },
        },
      },
      // #2214: アイコンだけのボタン・切り替えボタンの押せる範囲を縦横 44px 以上にする。
      // MUI 既定は IconButton が約40px（small は約30px）、ToggleButton small が約37px。
      // アイコンや文字の大きさは変えず、最小の大きさだけを広げる（中身は中央に寄る）。
      // 管理画面・企業ポータルは別のテーマ（lib/admin/theme.ts・lib/company/theme.ts）なので影響しない。
      MuiIconButton: {
        styleOverrides: {
          root: { minWidth: TOUCH_TARGET_MIN, minHeight: TOUCH_TARGET_MIN },
        },
      },
      MuiToggleButton: {
        styleOverrides: {
          root: { minWidth: TOUCH_TARGET_MIN, minHeight: TOUCH_TARGET_MIN },
        },
      },
      // Autocomplete の ▼（popupIndicator）・×（clearIndicator）も中身は IconButton なので、上の 44px が効いてしまう。
      // MUI は入力欄の右に、この2つの分の余白を固定で取っている（▼だけで 39px・両方で 65px）ため、44px にすると
      // 入力した文字の上に重なる（相関図の企業検索。#2624 のレビュー）。▼・× は Tab で止まらず（tabIndex -1）、
      // 入力欄そのものを押しても開けるので、44px の対象から外して MUI 既定の大きさに戻す。
      MuiAutocomplete: {
        styleOverrides: {
          popupIndicator: { minWidth: 'auto', minHeight: 'auto' },
          clearIndicator: { minWidth: 'auto', minHeight: 'auto' },
        },
      },
      // Checkbox・Radio は既定の余白 9px だと、24px のアイコンと合わせて 42px。余白を 10px にして 44px にする。
      // 呼び出し側ごとに書くと漏れる（/company-entry の同意が 42px のままだった。#2624 のレビュー）ので、ここで1か所にする。
      MuiCheckbox: {
        styleOverrides: {
          root: { padding: CHECK_CONTROL_PADDING },
        },
      },
      MuiRadio: {
        styleOverrides: {
          root: { padding: CHECK_CONTROL_PADDING },
        },
      },
      // 押せる Chip（onClick を渡したもの）は、既定の高さ 32px では足りないので 44px にする。角は丸いまま。
      MuiChip: {
        styleOverrides: {
          clickable: { height: TOUCH_TARGET_MIN, borderRadius: TOUCH_TARGET_MIN / 2 },
        },
      },
      MuiCard: {
        styleOverrides: {
          root: {
            border: mode === 'high-contrast' ? `2px solid ${p.primary}` : '1px solid #d0d7de',
          },
        },
      },
    },
  })
}
