// 要素の `:focus-visible` の規則に書かれた outline を、文書のスタイルシートから探す（#2219 のテストで使う）。
// jsdom は :focus-visible を getComputedStyle に反映しないため、emotion が入れた規則そのものを見る。
export function focusVisibleOutline(el: Element): string | undefined {
  for (const sheet of Array.from(document.styleSheets)) {
    for (const rule of Array.from(sheet.cssRules)) {
      if (!(rule instanceof CSSStyleRule)) continue
      if (Array.from(el.classList).some((cls) => rule.selectorText.includes(`.${cls}:focus-visible`))) {
        return rule.style.outline
      }
    }
  }
  return undefined
}
