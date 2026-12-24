import { withTermsConsentRedirect } from '@/lib/terms-fetch'

// 各画面の fetch 開始前に、同意が必要という API 応答だけを共通で処理する。
window.fetch = withTermsConsentRedirect(window.fetch.bind(window), window.location)
