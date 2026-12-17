export function fixUserNameMojibake(name: string): string {
  if (!/[Ãå][^\s]/.test(name)) return name

  // Latin-1 で表せない文字はバイトへの変換時に欠落するため、元の氏名を返す。
  const codeUnits = Array.from(name, (character) => character.charCodeAt(0))
  if (codeUnits.some((codeUnit) => codeUnit > 0xff)) return name

  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(codeUnits))
  } catch {
    return name
  }
}
