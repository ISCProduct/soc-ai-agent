/**
 * 一覧 API の応答として扱ってよいか（配列、または 0 件の null）。
 * 空本文の 200（undefined）や想定外の形は読み込み失敗として扱う。
 */
export function isListOrNull<T>(value: T[] | null | undefined): value is T[] | null {
  return value === null || Array.isArray(value)
}
