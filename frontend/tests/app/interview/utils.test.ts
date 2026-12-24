/**
 * @jest-environment jsdom
 */
import { resolveCompanyByName, mergeResolvedCompany, buildCompanyInfo, getNextAvatarGender } from '@/app/interview/utils'

describe('resolveCompanyByName', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('空文字の場合は id=0 の空エントリを返す', async () => {
    const result = await resolveCompanyByName('  ')
    expect(result).toEqual({ id: 0, name: '' })
  })

  it('DB に完全一致する企業が見つかれば id を解決する', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        companies: [
          { id: 42, name: '株式会社テスト', industry: 'IT' },
        ],
      }),
    }) as unknown as typeof fetch

    const result = await resolveCompanyByName('株式会社テスト')

    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringContaining('/api/companies?'),
      expect.objectContaining({ cache: 'no-store' }),
    )
    expect(result).toEqual({ id: 42, name: '株式会社テスト', industry: 'IT' })
  })

  it('fallback は解決済みデータより優先されない基本フィールド以外を補完する', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        companies: [{ id: 7, name: '未来株式会社' }],
      }),
    }) as unknown as typeof fetch

    const result = await resolveCompanyByName('未来株式会社', { industry: '製造業' })

    expect(result).toEqual({ id: 7, name: '未来株式会社', industry: '製造業' })
  })

  it('一致する企業が見つからない場合は id=0 で fallback を保持する', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ companies: [] }),
    }) as unknown as typeof fetch

    const result = await resolveCompanyByName('未登録企業', { description: '説明' })

    expect(result).toEqual({ id: 0, name: '未登録企業', description: '説明' })
  })

  it('fetch が失敗した場合も id=0 のフォールバックを返す', async () => {
    global.fetch = jest.fn().mockRejectedValue(new Error('network error')) as unknown as typeof fetch

    const result = await resolveCompanyByName('エラー企業')

    expect(result).toEqual({ id: 0, name: 'エラー企業' })
  })

  it('load を渡すとその結果から完全一致を探し、自分では fetch しない', async () => {
    global.fetch = jest.fn() as unknown as typeof fetch
    const load = jest.fn().mockResolvedValue([{ id: 5, name: '共有株式会社' }])

    const result = await resolveCompanyByName(' 共有株式会社 ', { description: '説明' }, load)

    expect(load).toHaveBeenCalledWith('共有株式会社')
    expect(global.fetch).not.toHaveBeenCalled()
    expect(result).toEqual({ id: 5, name: '共有株式会社', description: '説明' })
  })

  it('load が失敗しても id=0 のフォールバックを返す', async () => {
    const load = jest.fn().mockRejectedValue(new Error('企業一覧の取得に失敗しました'))

    const result = await resolveCompanyByName('失敗企業', undefined, load)

    expect(result).toEqual({ id: 0, name: '失敗企業' })
  })

  it('レスポンスが ok でない場合も id=0 のフォールバックを返す', async () => {
    global.fetch = jest.fn().mockResolvedValue({ ok: false }) as unknown as typeof fetch

    const result = await resolveCompanyByName('失敗企業')

    expect(result).toEqual({ id: 0, name: '失敗企業' })
  })
})

describe('mergeResolvedCompany', () => {
  it('選択名が変わっている場合は prev を維持する', () => {
    // await 中にユーザーが別企業へ切り替えたケース
    expect(
      mergeResolvedCompany({ id: 0, name: 'B社' }, 'A社', { id: 2, name: 'A社' }),
    ).toEqual({ id: 0, name: 'B社' })
  })

  it('正の id を id:0 の失敗結果で上書きしない', () => {
    const prev = { id: 99, name: '登録株式会社' }
    const resolved = { id: 0, name: '登録株式会社' }
    expect(mergeResolvedCompany(prev, '登録株式会社', resolved)).toEqual(prev)
  })

  it('名前が一致し resolved が正の id なら更新する', () => {
    const prev = { id: 0, name: '登録株式会社' }
    const resolved = { id: 42, name: '登録株式会社', industry: 'IT' }
    expect(mergeResolvedCompany(prev, '登録株式会社', resolved)).toEqual(resolved)
  })

  // SOCAIAGENT-1030: 入力中の仮選択は、登録企業に解決できたときだけ確定する
  it('仮選択が登録企業に解決できたら確定する', () => {
    const prev = { id: 0, name: '登録株式会社', provisional: true }
    expect(mergeResolvedCompany(prev, '登録株式会社', { id: 42, name: '登録株式会社', provisional: true })?.provisional).toBeUndefined()
  })

  it('仮選択が解決できない（id:0）うちは仮選択のまま', () => {
    const prev = { id: 0, name: '未登録株式会社', provisional: true }
    expect(mergeResolvedCompany(prev, '未登録株式会社', { id: 0, name: '未登録株式会社' })?.provisional).toBe(true)
  })

  it('確定した選択（Web 検索の結果など）は、解決できなくても仮選択に戻さない', () => {
    const prev = { id: 0, name: 'Web株式会社', description: '説明' }
    expect(mergeResolvedCompany(prev, 'Web株式会社', { id: 0, name: 'Web株式会社', description: '説明' })?.provisional).toBeUndefined()
  })

  it('prev が null なら null のまま', () => {
    expect(mergeResolvedCompany(null, 'X', { id: 1, name: 'X' })).toBeNull()
  })
})

describe('buildCompanyInfo', () => {
  it('null / undefined の場合は空文字を返す', () => {
    expect(buildCompanyInfo(null)).toBe('')
    expect(buildCompanyInfo(undefined)).toBe('')
  })

  it('企業フィールドを / 区切りで結合する', () => {
    expect(
      buildCompanyInfo({
        id: 1,
        name: 'テスト社',
        description: '説明',
        main_business: '事業',
        culture: '文化',
        work_style: 'リモート',
        welfare_details: '住宅手当',
      }),
    ).toBe('説明 / 事業 / 企業文化: 文化 / 働き方: リモート / 福利厚生: 住宅手当')
  })

  it('空のフィールドは除外する', () => {
    expect(
      buildCompanyInfo({
        id: 1,
        name: 'テスト社',
        description: '説明のみ',
      }),
    ).toBe('説明のみ')
  })
})

describe('getNextAvatarGender', () => {
  const KEY = 'interview_avatar_index'

  beforeEach(() => {
    localStorage.clear()
  })

  it('呼び出しごとに male / female を交互に返す', () => {
    expect(getNextAvatarGender()).toBe('male')
    expect(getNextAvatarGender()).toBe('female')
    expect(getNextAvatarGender()).toBe('male')
  })

  it('localStorage にインデックスを永続化する', () => {
    getNextAvatarGender()
    expect(localStorage.getItem(KEY)).toBe('1')
    getNextAvatarGender()
    expect(localStorage.getItem(KEY)).toBe('2')
  })

  it('localStorage が使用できない場合は male を返す', () => {
    const spy = jest.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('unavailable')
    })
    expect(getNextAvatarGender()).toBe('male')
    spy.mockRestore()
  })
})
