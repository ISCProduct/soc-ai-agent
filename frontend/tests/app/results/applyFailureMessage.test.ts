import { applyFailureMessage, emailFailureMessage } from '@/app/results/utils'

const MSG_OFFLINE = '通信できませんでした。接続を確認して、もう一度お試しください。'
const MSG_DUPLICATE = 'この企業にはすでに応募しています。選考管理で状況を確認できます。'
const MSG_RELOAD = '推薦結果が更新されたため応募できませんでした。画面を再読み込みしてからもう一度お試しください。'
const MSG_APPLY_RETRY = '応募できませんでした。時間をおいてもう一度お試しください。'
const MSG_EMAIL_RETRY = 'メールを送信できませんでした。時間をおいてもう一度お試しください。'

// 表示文に「英字だけの文言」（例: Failed to apply）が紛れ込んでいないこと
const expectNoEnglishOnlyPhrase = (message: string) => {
  expect(message).not.toMatch(/[A-Za-z]{2,}(\s+[A-Za-z]{2,})+/)
  expect(message).toMatch(/[\u3040-\u30ff\u4e00-\u9fff]/)
}

describe('applyFailureMessage', () => {
  const longJapanese = 'あ'.repeat(201)
  it.each([
    ['通信断', null, undefined, MSG_OFFLINE],
    ['409 重複', 409, 'duplicate_active_application', MSG_DUPLICATE],
    ['本文が重複コード', 400, 'duplicate_active_application', MSG_DUPLICATE],
    ['404 match not found', 404, 'match not found', MSG_RELOAD],
    ['400 英語', 400, 'Invalid request body', MSG_RELOAD],
    ['403 日本語はそのまま', 403, '応募は現在受け付けていません', '応募は現在受け付けていません'],
    ['500 英語', 500, 'Internal server error', MSG_APPLY_RETRY],
    ['500 日本語はそのまま', 500, '時間がかかっています', '時間がかかっています'],
    ['201文字超の日本語は既定文', 500, longJapanese, MSG_APPLY_RETRY],
    ['本文なし', 502, undefined, MSG_APPLY_RETRY],
  ])('%s', (_label, status, body, expected) => {
    const result = applyFailureMessage(status, body)
    expect(result.message).toBe(expected)
    expectNoEnglishOnlyPhrase(result.message)
  })

  it('重複のときだけ選考管理への導線を返す', () => {
    expect(applyFailureMessage(409, 'duplicate_active_application')).toEqual({
      message: MSG_DUPLICATE,
      actionHref: '/applications',
      actionLabel: '選考管理を見る',
    })
    expect(applyFailureMessage(500, undefined).actionHref).toBeUndefined()
  })
})

describe('emailFailureMessage', () => {
  it.each([
    ['fetch の TypeError', new TypeError('Failed to fetch'), MSG_OFFLINE],
    ['Failed to fetch の Error', new Error('Failed to fetch'), MSG_OFFLINE],
    ['英語の失敗', new Error('Send report error: Internal Server Error'), MSG_EMAIL_RETRY],
    ['日本語はそのまま', new Error('メールアドレスが未登録です'), 'メールアドレスが未登録です'],
    ['Error 以外', 'oops', MSG_EMAIL_RETRY],
  ])('%s', (_label, err, expected) => {
    const message = emailFailureMessage(err)
    expect(message).toBe(expected)
    expectNoEnglishOnlyPhrase(message)
  })
})
