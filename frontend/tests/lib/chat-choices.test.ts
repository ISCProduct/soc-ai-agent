import {
  buildChoiceOutgoingMessage,
  resolveChatOutgoingMessage,
  type ChatChoiceOption,
} from '@/lib/chat-choices'

const choices: ChatChoiceOption[] = [
  { value: '1', label: '1', text: '新しい技術やツールに触れる' },
  { value: '2', label: '2', text: '仕組みを考えたり設計する' },
  { value: '3', label: '3', text: '人と関わりながら進める' },
  { value: '5', label: '5', text: 'その他（自由記述）' },
]

describe('resolveChatOutgoingMessage', () => {
  it('選択肢記号はそのまま返す', () => {
    expect(resolveChatOutgoingMessage('1', choices, false)).toBe('1')
    expect(resolveChatOutgoingMessage('a', [{ value: 'A', label: 'A', text: '主導' }], false)).toBe('A')
  })

  it('選択肢ラベルの自由入力を記号へ正規化する', () => {
    expect(resolveChatOutgoingMessage('新しい技術やツールに触れる', choices, false)).toBe('1')
    expect(resolveChatOutgoingMessage('仕組みを考えたり設計する', choices, false)).toBe('2')
  })

  it('その他活性時や不一致の自由記述は原文のまま', () => {
    expect(resolveChatOutgoingMessage('自分のペースで学びたい', choices, true)).toBe(
      '自分のペースで学びたい',
    )
    expect(resolveChatOutgoingMessage('自分のペースで学びたい', choices, false)).toBe(
      '自分のペースで学びたい',
    )
  })

  it('否定や複数の希望を含む文章は、選択肢の部分一致で番号にしない', () => {
    const industries: ChatChoiceOption[] = [
      { value: '1', label: '1', text: 'IT・ソフトウェア' },
      { value: '2', label: '2', text: '金融・保険' },
    ]
    const places: ChatChoiceOption[] = [{ value: '2', label: '2', text: '神奈川県' }]
    expect(resolveChatOutgoingMessage('IT・ソフトウェア以外がいい', industries, false)).toBe('IT・ソフトウェア以外がいい')
    expect(resolveChatOutgoingMessage('IT・ソフトウェアと金融・保険', industries, false)).toBe('IT・ソフトウェアと金融・保険')
    expect(resolveChatOutgoingMessage('神奈川県以外がいい', places, false)).toBe('神奈川県以外がいい')
    expect(resolveChatOutgoingMessage('IT・ソフトウェアがいい', industries, false)).toBe('1')
  })

  it('理由の中の「ない」だけでは否定にせず、選択肢に解決する', () => {
    expect(resolveChatOutgoingMessage('新しい技術やツールに触れるを選びます。人に頼らないので', choices, false)).toBe('1')
  })

  it('選択肢の全文と完全一致する候補があれば、それを優先する', () => {
    const skills: ChatChoiceOption[] = [
      { value: '1', label: '1', text: 'データ分析' },
      { value: '2', label: '2', text: 'データ分析・可視化' },
    ]
    expect(resolveChatOutgoingMessage('データ分析', skills, false)).toBe('1')
    expect(resolveChatOutgoingMessage('データ分析・可視化', skills, false)).toBe('2')
  })

  it('否定の言い回しを含む文章は原文のまま', () => {
    const industries: ChatChoiceOption[] = [{ value: '1', label: '1', text: 'IT・ソフトウェア' }]
    for (const text of ['IT・ソフトウェアではない', 'IT・ソフトウェアじゃないところ', 'IT・ソフトウェアはやりたくない', 'IT・ソフトウェアは希望しない', 'IT・ソフトウェアではなく営業']) {
      expect(resolveChatOutgoingMessage(text, industries, false)).toBe(text)
    }
  })

  it('選択肢が無いときは原文のまま', () => {
    expect(resolveChatOutgoingMessage('こんにちは', [], false)).toBe('こんにちは')
  })
})

describe('buildChoiceOutgoingMessage', () => {
  it('理由なしは記号のみ', () => {
    expect(buildChoiceOutgoingMessage('A', '')).toBe('A')
    expect(buildChoiceOutgoingMessage('1', '  ')).toBe('1')
  })

  it('理由ありは A: 理由 形式', () => {
    expect(buildChoiceOutgoingMessage('A', 'チームで進めたい')).toBe('A: チームで進めたい')
    expect(buildChoiceOutgoingMessage('2', '設計が好き')).toBe('2: 設計が好き')
  })
})
