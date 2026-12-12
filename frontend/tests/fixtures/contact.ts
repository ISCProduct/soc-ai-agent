// お問い合わせ（SOCAIAGENT-895）の 400 応答。BFF のテストと画面のテストで同じ値を使い、
// 「Backend の実際の応答 → BFF の出力 → 画面の表示」がつながっていることを確かめる。

// Backend が入力エラーで返す本文（middleware.CustomHTTPErrorHandler の形。400 の code は VALIDATION_ERROR）
export const CONTACT_BACKEND_400_BODY = {
  error: 'メールアドレスの形式が正しくありません',
  code: 'VALIDATION_ERROR',
}

// 上の本文を受けた /api/contact（BFF）が画面へ返す本文
export const CONTACT_BFF_400_BODY = {
  error: '入力内容を確認してください。',
  status: 400,
  detail: 'メールアドレスの形式が正しくありません',
}
