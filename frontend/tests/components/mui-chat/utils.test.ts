import { BRAND_LOGO_COLOR } from '@/lib/brand'
import {
  CHAT_ACCENT,
  CHAT_BRAND,
  CHAT_STOP_TEXT,
  CHAT_WARN_TEXT,
  INITIAL_GREETING,
  CHAT_UNSENT_DRAFT_KEY,
  clearChatSessionOnEnd,
  computeProgressTotals,
  extractChoices,
  findLastAssistantQuestionMessage,
  isValidationFeedbackMessage,
  isValidationTerminationMessage,
  jobCategoryStorageKey,
  makeMessageId,
  readStoredJobCategoryId,
  shouldAutoScrollToBottom,
  shouldSendChatOnKeyDown,
  stripChoiceLines,
  writeStoredJobCategoryId,
  historyToMessages,
  isHistoryCompletionMessage,
  CHAT_COMPLETION_MESSAGE,
} from '@/components/mui-chat/utils'

describe('extractChoices', () => {
  it('A) 形式の選択肢を抽出する', () => {
    const content = [
      'どの働き方が好みですか？',
      '',
      'A) リモート中心',
      'B) オフィス中心',
      'C) ハイブリッド',
    ].join('\n')

    expect(extractChoices(content)).toEqual([
      { value: 'A', label: 'A', text: 'リモート中心' },
      { value: 'B', label: 'B', text: 'オフィス中心' },
      { value: 'C', label: 'C', text: 'ハイブリッド' },
    ])
  })

  it('1) / 1. 形式の選択肢を抽出する', () => {
    const content = ['質問文', '1) 新しい技術', '2. 設計', '3．人と関わる'].join('\n')

    expect(extractChoices(content)).toEqual([
      { value: '1', label: '1', text: '新しい技術' },
      { value: '2', label: '2', text: '設計' },
      { value: '3', label: '3', text: '人と関わる' },
    ])
  })

  it('A： / A、 / A. 形式も抽出する', () => {
    const content = ['A：主導する', 'B、サポートする', 'C. 状況次第'].join('\n')

    expect(extractChoices(content)).toEqual([
      { value: 'A', label: 'A', text: '主導する' },
      { value: 'B', label: 'B', text: 'サポートする' },
      { value: 'C', label: 'C', text: '状況次第' },
    ])
  })

  it('空行はスキップし、選択肢以外の行は無視する', () => {
    const content = [
      '説明文です。',
      '',
      '   ',
      'A) 選択肢A',
      '補足コメント',
      'B) 選択肢B',
      '',
    ].join('\n')

    expect(extractChoices(content)).toEqual([
      { value: 'A', label: 'A', text: '選択肢A' },
      { value: 'B', label: 'B', text: '選択肢B' },
    ])
  })

  it('選択肢が無い場合は空配列を返す', () => {
    expect(extractChoices('こんにちは！\n\n質問です。')).toEqual([])
    expect(extractChoices('')).toEqual([])
  })
})

describe('makeMessageId / INITIAL_GREETING', () => {
  it('makeMessageId は一意な文字列を返す', () => {
    const a = makeMessageId()
    const b = makeMessageId()
    expect(a).not.toBe(b)
    expect(a.length).toBeGreaterThan(0)
  })

  it('INITIAL_GREETING は最初の質問まで案内する', () => {
    // 以前は「キャリアエージェント」という名乗りを固定していたが、
    // 人を名乗らない方針に変えたので、保証したいこと自体を書く。
    expect(INITIAL_GREETING).toContain('どんな仕事に興味がありますか')
  })
})

describe('clearChatSessionOnEnd', () => {
  function createMemoryStorage(initial: Record<string, string> = {}) {
    const store = { ...initial }
    return {
      getItem: (key: string) => (key in store ? store[key] : null),
      setItem: (key: string, value: string) => {
        store[key] = value
      },
      removeItem: (key: string) => {
        delete store[key]
      },
      _store: store,
    }
  }

  it('sessionId 削除前に chat_cache_ と職種IDを消す', () => {
    const sessionStorage = createMemoryStorage({
      chatSessionId: 'sess-42',
      chatMessages: '[]',
      [jobCategoryStorageKey('sess-42')]: '3',
    })
    const localStorage = createMemoryStorage({
      'chat_cache_sess-42': 'cached',
      chatMessages: '[]',
      chat_session_id: 'sess-42',
    })

    clearChatSessionOnEnd({ sessionStorage, localStorage })

    expect(localStorage._store['chat_cache_sess-42']).toBeUndefined()
    expect(sessionStorage._store[jobCategoryStorageKey('sess-42')]).toBeUndefined()
    expect(sessionStorage._store.chatSessionId).toBeUndefined()
    expect(sessionStorage._store.chatMessages).toBeUndefined()
    expect(localStorage._store.chatMessages).toBeUndefined()
    expect(localStorage._store.chat_session_id).toBeUndefined()
  })

  it('送れなかった文章も消す（ログアウトのあと、共用 PC で次の利用者の入力欄に出さない）', () => {
    const sessionStorage = createMemoryStorage({
      chatSessionId: 'sess-42',
      [CHAT_UNSENT_DRAFT_KEY]: JSON.stringify({ text: '前の学生の文章', userId: 1 }),
    })
    const localStorage = createMemoryStorage()

    clearChatSessionOnEnd({ sessionStorage, localStorage })

    expect(sessionStorage._store[CHAT_UNSENT_DRAFT_KEY]).toBeUndefined()
  })

  it('sessionId が無い場合も他キーは削除する', () => {
    const sessionStorage = createMemoryStorage({ chatMessages: '[]' })
    const localStorage = createMemoryStorage({
      chatMessages: '[]',
      chat_session_id: 'x',
    })

    clearChatSessionOnEnd({ sessionStorage, localStorage })

    expect(sessionStorage._store.chatMessages).toBeUndefined()
    expect(localStorage._store.chat_session_id).toBeUndefined()
  })
})

describe('job category storage', () => {
  function createMemoryStorage(initial: Record<string, string> = {}) {
    const store = { ...initial }
    return {
      getItem: (key: string) => (key in store ? store[key] : null),
      setItem: (key: string, value: string) => {
        store[key] = value
      },
      removeItem: (key: string) => {
        delete store[key]
      },
      _store: store,
    }
  }

  it('職種IDを読み書きできる', () => {
    const storage = createMemoryStorage()
    writeStoredJobCategoryId('s1', 7, storage)
    expect(readStoredJobCategoryId('s1', storage)).toBe(7)
    writeStoredJobCategoryId('s1', 0, storage)
    expect(readStoredJobCategoryId('s1', storage)).toBe(0)
  })
})

describe('shouldSendChatOnKeyDown', () => {
  it('Enter 単独では送信しない', () => {
    expect(shouldSendChatOnKeyDown({ key: 'Enter', ctrlKey: false, metaKey: false })).toBe(false)
  })

  it('Ctrl+Enter / Meta+Enter で送信する', () => {
    expect(shouldSendChatOnKeyDown({ key: 'Enter', ctrlKey: true, metaKey: false })).toBe(true)
    expect(shouldSendChatOnKeyDown({ key: 'Enter', ctrlKey: false, metaKey: true })).toBe(true)
  })

  it('IME 変換中は送信しない', () => {
    expect(
      shouldSendChatOnKeyDown({
        key: 'Enter',
        ctrlKey: true,
        metaKey: false,
        isComposing: true,
      }),
    ).toBe(false)
  })
})

describe('stripChoiceLines', () => {
  it('選択肢行を除去して質問文を残す', () => {
    const content = [
      'どの働き方が好みですか？',
      '',
      'A) リモート中心',
      'B) オフィス中心',
      '補足です',
    ].join('\n')
    expect(stripChoiceLines(content)).toBe('どの働き方が好みですか？\n\n補足です')
  })
})

describe('computeProgressTotals', () => {
  it('judgmentPercent があれば、質問数から出した割合ではなくそれを割合にする（0〜100に丸める）', () => {
    const base = { phases: null, questionCount: 3, totalQuestions: 15 }
    expect(computeProgressTotals({ ...base, judgmentPercent: 72 }).percent).toBe(72)
    expect(computeProgressTotals({ ...base, judgmentPercent: 0 }).percent).toBe(0)
    expect(computeProgressTotals({ ...base, judgmentPercent: 140 }).percent).toBe(100)
    expect(computeProgressTotals({ ...base, judgmentPercent: -5 }).percent).toBe(0)
    // 届いていない（旧いバックエンド）ときは、従来どおり質問数から
    expect(computeProgressTotals({ ...base, judgmentPercent: null }).percent).toBe(20)
    expect(computeProgressTotals(base).percent).toBe(20)
  })

  it('フェーズの想定総数を required に使う（asked ではない）', () => {
    const totals = computeProgressTotals({
      phases: [
        { valid_answers: 2, questions_asked: 2, min_questions: 3, max_questions: 5 },
        { valid_answers: 0, questions_asked: 0, min_questions: 2, max_questions: 4 },
      ],
      questionCount: 2,
      totalQuestions: 15,
    })
    expect(totals.required).toBe(9)
    expect(totals.valid).toBe(2)
    expect(totals.percent).toBe(Math.round((2 / 9) * 100))
  })

  it('フェーズ無しなら totalQuestions ベース', () => {
    expect(
      computeProgressTotals({ phases: null, questionCount: 3, totalQuestions: 15 }),
    ).toEqual({ valid: 3, required: 15, percent: 20 })
  })
})

describe('shouldAutoScrollToBottom', () => {
  it('下部付近なら true', () => {
    expect(
      shouldAutoScrollToBottom({
        scrollHeight: 1000,
        scrollTop: 900,
        clientHeight: 100,
        thresholdPx: 120,
      }),
    ).toBe(true)
  })

  it('上部を見ているときは false', () => {
    expect(
      shouldAutoScrollToBottom({
        scrollHeight: 1000,
        scrollTop: 0,
        clientHeight: 100,
        thresholdPx: 120,
      }),
    ).toBe(false)
  })
})

describe('チャットの色', () => {
  /** 相対輝度（WCAG 2.x）。 */
  function luminance(hex: string): number {
    const c = hex.replace('#', '')
    const channels = [0, 2, 4].map((i) => {
      const v = parseInt(c.slice(i, i + 2), 16) / 255
      return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
    })
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
  }
  function contrast(a: string, b: string): number {
    const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
    return (hi + 0.05) / (lo + 0.05)
  }

  it('ブランド橙はロゴと同じ値を保つ', () => {
    // 文字を載せない装飾にだけ使う前提で、ブランド同一性は維持する。
    expect(CHAT_BRAND).toBe(BRAND_LOGO_COLOR)
  })

  it('ブランド橙は文字には使えない（だから装飾限定にしている）', () => {
    // この前提が崩れたら、用途を分けている理由も変わる。
    expect(contrast(CHAT_BRAND, '#FFFFFF')).toBeLessThan(4.5)
  })

  it('文字と塗りに使う色は白文字で AA を満たす', () => {
    expect(contrast(CHAT_ACCENT, '#FFFFFF')).toBeGreaterThanOrEqual(4.5)
  })

  it('注意・打ち切りの文字色は白地で AA を満たす', () => {
    expect(contrast(CHAT_WARN_TEXT, '#FFFFFF')).toBeGreaterThanOrEqual(4.5)
    expect(contrast(CHAT_STOP_TEXT, '#FFFFFF')).toBeGreaterThanOrEqual(4.5)
  })
})

describe('findLastAssistantQuestionMessage', () => {
  it('警告メッセージを飛ばして直前の質問を返す', () => {
    const messages = [
      { role: 'assistant', content: 'A) はい\nB) いいえ' },
      { role: 'user', content: 'typo' },
      {
        role: 'assistant',
        content: '書かれた内容にはお答えできません。質問に回答してください。（1/3回目の警告）',
      },
    ]
    expect(findLastAssistantQuestionMessage(messages)?.content).toBe('A) はい\nB) いいえ')
  })

  it('警告が複数あっても最初の質問を返す', () => {
    const q = 'A) 要件が曖昧\nB) 技術制約'
    const messages = [
      { role: 'assistant', content: q },
      { role: 'user', content: 'あ' },
      {
        role: 'assistant',
        content: '書かれた内容にはお答えできません。質問に回答してください。（1/3回目の警告）',
      },
      { role: 'user', content: 'ああ' },
      {
        role: 'assistant',
        content: '書かれた内容にはお答えできません。質問に回答してください。（2/3回目の警告）',
      },
    ]
    expect(findLastAssistantQuestionMessage(messages)?.content).toBe(q)
  })
})

describe('isValidationFeedbackMessage', () => {
  it('警告と終了メッセージを判定する', () => {
    expect(
      isValidationFeedbackMessage(
        '書かれた内容にはお答えできません。質問に回答してください。（1/3回目の警告）',
      ),
    ).toBe(true)
    expect(
      isValidationFeedbackMessage('質問と関係のない内容が3回続いたため、チャットを終了させていただきます。'),
    ).toBe(true)
    expect(isValidationFeedbackMessage('一番近いものを選んでください')).toBe(false)
  })
})

describe('案内・打ち切りの判定', () => {
  // Backend/internal/services/chat/chat_answer_validator.go の
  // validationMarkers と同じ文字列を見ている。片方だけ変えると、
  // 画面側が案内文を「直近の質問」として拾い、選択肢の復元が壊れる。
  const retry =
    'いまの質問に対する答えとして受け取れませんでした。質問に沿った内容でもう一度お願いします。選択肢が出ているときは、そこから選んでも大丈夫です。'
  const terminated =
    'うまく受け取れないまま続いたため、このチャットを終了しました。新しく始めれば最初からやり直せます。'

  it('新しい案内文を判定できる', () => {
    expect(isValidationFeedbackMessage(retry)).toBe(true)
    expect(isValidationTerminationMessage(retry)).toBe(false)
  })

  it('新しい打ち切り文を判定できる', () => {
    expect(isValidationFeedbackMessage(terminated)).toBe(true)
    expect(isValidationTerminationMessage(terminated)).toBe(true)
  })

  it('旧文言も判定できる（保存済みデータが残っているため）', () => {
    const legacyRetry = '書かれた内容にはお答えできません。質問に回答してください。（1/3回目の警告）'
    const legacyStop = '質問と関係のない内容が3回続いたため、チャットを終了させていただきます。'
    expect(isValidationFeedbackMessage(legacyRetry)).toBe(true)
    expect(isValidationTerminationMessage(legacyStop)).toBe(true)
  })

  it('普通の質問は案内文と見なさない', () => {
    expect(isValidationFeedbackMessage('どんな仕事に興味がありますか？')).toBe(false)
    expect(isValidationTerminationMessage('どんな仕事に興味がありますか？')).toBe(false)
  })

  it('案内文は直近の質問として拾わない', () => {
    const messages = [
      { role: 'assistant', content: 'A) はい\nB) いいえ' },
      { role: 'user', content: 'あ' },
      { role: 'assistant', content: retry },
    ]
    expect(findLastAssistantQuestionMessage(messages)?.content).toContain('A) はい')
  })
})

describe('最初の案内（INITIAL_GREETING）', () => {
  it('AIが応答していることを示す', () => {
    // 人と話していると受け取られないようにする（NN/g）。
    expect(INITIAL_GREETING).toContain('AI')
  })

  it('人を名乗らない', () => {
    // 旧文は「IT業界専門のキャリアエージェントです」と名乗るだけだった。
    expect(INITIAL_GREETING).not.toContain('キャリアエージェントです')
  })

  it('できないことを明示する', () => {
    // 範囲を限った方が満足度が高い（NN/g）。
    expect(INITIAL_GREETING).toContain('できないのは')
  })

  it('相談先を示す', () => {
    expect(INITIAL_GREETING).toContain('先生')
  })

  it('結果を断定しない', () => {
    // §6: AIが出した情報を確定情報のように見せない。
    for (const ng of ['最適な', '必ず', '確実']) {
      expect(INITIAL_GREETING).not.toContain(ng)
    }
  })

  it('最初の質問まで辿り着ける長さに収める', () => {
    // 会話型は一度に少ししか表示できない。長いと読み飛ばされる。
    expect(INITIAL_GREETING.length).toBeLessThan(220)
  })
})

/**
 * 履歴→表示用メッセージの変換（#SOCAIAGENT-417）。
 *
 * useMuiChat の中に埋まっていて、画面を描かないと検証できなかった。
 * Loading と Empty の切り替えはこの結果が0件かどうかで決まるので、
 * ここだけ単体で確かめられるようにする。
 */
describe('historyToMessages', () => {
  it('APIの履歴を表示用メッセージに移す', () => {
    const messages = historyToMessages([
      { id: 7, role: 'assistant', content: '質問です', created_at: '2026-10-01T09:05:00Z' },
      { id: 8, role: 'user', content: '回答です', created_at: '2026-10-01T09:06:00Z' },
    ])

    expect(messages).toHaveLength(2)
    expect(messages[0]).toMatchObject({ id: '7', role: 'assistant', content: '質問です' })
    expect(messages[0].timestamp.toISOString()).toBe('2026-10-01T09:05:00.000Z')
    expect(messages[1]).toMatchObject({ id: '8', role: 'user' })
  })

  it('履歴が無ければ空で返す', () => {
    // 空なら呼び出し側が挨拶を入れる。ここで挨拶を作らない。
    expect(historyToMessages([])).toEqual([])
    expect(historyToMessages(null)).toEqual([])
  })
})

describe('isHistoryCompletionMessage', () => {
  it('完了の案内を見分ける', () => {
    expect(isHistoryCompletionMessage('分析が完了しました！')).toBe(true)
    expect(isHistoryCompletionMessage('全てのフェーズが完了しています')).toBe(true)
    expect(isHistoryCompletionMessage('最適な企業をマッチングしました')).toBe(true)
  })

  // SOCAIAGENT-1012: 完了の案内から「最適」をやめた。新しい文も、過去の履歴に残る旧い文も完了と見分ける
  it.each([
    ['新しい完了の案内（フロントの定数）', CHAT_COMPLETION_MESSAGE],
    ['新しい完了の案内（バックエンドの文）', '分析が完了しました。回答と希望条件に近い企業を選びました。「結果を見る」から詳細を確認できます。'],
    ['旧い完了の案内（過去の履歴）', '分析が完了しました！あなたに最適な企業をマッチングしました。「結果を見る」ボタンから詳細をご確認ください。'],
    ['旧い完了の案内の後半だけ', 'あなたに最適な企業をマッチングしました。'],
  ])('%s を完了と見分ける', (_name, content) => {
    expect(isHistoryCompletionMessage(content)).toBe(true)
  })

  it('新しい完了の案内は「最適」と断定しない', () => {
    expect(CHAT_COMPLETION_MESSAGE).not.toContain('最適')
    expect(CHAT_COMPLETION_MESSAGE.startsWith('分析が完了しました')).toBe(true)
  })

  it('通常の質問は完了にしない', () => {
    expect(isHistoryCompletionMessage('次の質問です')).toBe(false)
    expect(isHistoryCompletionMessage('')).toBe(false)
    expect(isHistoryCompletionMessage(undefined)).toBe(false)
  })
})
