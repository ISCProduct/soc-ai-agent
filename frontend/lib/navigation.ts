/** 別のページ（自サイトの開始ルートや外部のサインイン画面）へ移る。テストで差し替えられるよう関数にしておく。 */
export function navigateTo(url: string): void {
  window.location.href = url
}
