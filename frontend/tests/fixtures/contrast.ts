// WCAG 2.x のコントラスト比を計算する（#2219 のテストで使う）。

export type Rgba = { r: number; g: number; b: number; a: number }

/** `#rgb`・`#rrggbb`・`rgb(…)`・`rgba(…)` を読む。 */
export function parseColor(color: string): Rgba {
  const rgba = color.match(/^rgba?\(([^)]+)\)$/)
  if (rgba) {
    const [r, g, b, a = '1'] = rgba[1].split(',').map((v) => v.trim())
    return { r: Number(r), g: Number(g), b: Number(b), a: Number(a) }
  }
  const hex = color.replace('#', '')
  const full = hex.length === 3 ? hex.split('').map((h) => h + h).join('') : hex
  const [r, g, b] = full.match(/../g)!.map((h) => parseInt(h, 16))
  return { r, g, b, a: 1 }
}

/** 半透明の色（MUI の文字色 rgba(0, 0, 0, 0.87) など）を、下の色に重ねた見た目の色にする。 */
export function over(fg: string, bg: string): Rgba {
  const f = parseColor(fg)
  const b = parseColor(bg)
  const mix = (x: number, y: number) => x * f.a + y * (1 - f.a)
  return { r: mix(f.r, b.r), g: mix(f.g, b.g), b: mix(f.b, b.b), a: 1 }
}

export function luminance({ r, g, b }: Rgba): number {
  const [lr, lg, lb] = [r, g, b].map((v) => {
    const c = v / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * lr + 0.7152 * lg + 0.0722 * lb
}

/** 文字（fg。半透明でもよい）と地（bg）のコントラスト比。 */
export function contrast(fg: string, bg: string): number {
  const [hi, lo] = [luminance(over(fg, bg)), luminance(parseColor(bg))].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}
