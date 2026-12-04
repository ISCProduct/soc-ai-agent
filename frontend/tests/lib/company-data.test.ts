import {
  unwrapCompanyListResponse,
  fetchCompanyRelations,
  fetchCompanyMarketInfo,
  fetchCompanySummary,
  formatEmployeeCount,
  CompanyDataFetchError,
} from '@/lib/company/data'

describe('formatEmployeeCount', () => {
  it('labels consolidated and standalone counts', () => {
    expect(formatEmployeeCount(101800, 'consolidated')).toBe('101,800名（連結）')
    expect(formatEmployeeCount(21934, 'standalone')).toBe('21,934名（単体）')
    expect(formatEmployeeCount(100)).toBe('100名')
    expect(formatEmployeeCount(0, 'consolidated')).toBe('')
  })
})

describe('unwrapCompanyListResponse', () => {
  it('returns a raw array as-is', () => {
    const list = [{ id: 1 }]
    expect(unwrapCompanyListResponse(list)).toBe(list)
  })

  it('unwraps { data: [...] } from buildProxyJsonResponse', () => {
    const list = [{ id: 2, relation_type: 'capital_subsidiary' }]
    expect(unwrapCompanyListResponse({ data: list })).toEqual(list)
  })

  it('returns [] for null, object without data array, or non-array data', () => {
    expect(unwrapCompanyListResponse(null)).toEqual([])
    expect(unwrapCompanyListResponse(undefined)).toEqual([])
    expect(unwrapCompanyListResponse({})).toEqual([])
    expect(unwrapCompanyListResponse({ data: 'x' })).toEqual([])
    expect(unwrapCompanyListResponse({ error: 'fail' })).toEqual([])
  })
})

describe('fetchCompanyRelations', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('unwraps proxied array payload', async () => {
    const relations = [{ id: 1, relation_type: 'capital_subsidiary', description: '' }]
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ data: relations }),
    }) as unknown as typeof fetch

    await expect(fetchCompanyRelations()).resolves.toEqual(relations)
  })

  it('accepts a raw array payload', async () => {
    const relations = [{ id: 2, relation_type: 'capital_parent', description: '' }]
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => relations,
    }) as unknown as typeof fetch

    await expect(fetchCompanyRelations()).resolves.toEqual(relations)
  })

  it('throws CompanyDataFetchError on HTTP failure', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 500,
    }) as unknown as typeof fetch

    await expect(fetchCompanyRelations()).rejects.toBeInstanceOf(CompanyDataFetchError)
  })
})

describe('fetchCompanyMarketInfo', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('unwraps proxied array payload', async () => {
    const market = [{ id: 1, company_id: 9, market_type: 'prime', is_listed: true }]
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ data: market }),
    }) as unknown as typeof fetch

    await expect(fetchCompanyMarketInfo()).resolves.toEqual(market)
  })

  it('accepts a raw array payload', async () => {
    const market = [{ id: 2, company_id: 10, market_type: 'standard', is_listed: true }]
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => market,
    }) as unknown as typeof fetch

    await expect(fetchCompanyMarketInfo()).resolves.toEqual(market)
  })
})

describe('fetchCompanySummary', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it.each([
    ['AI取得', { source_type: 'web_search', last_fetch_confidence: 'high' }, undefined],
    ['公的DB', { source_type: 'gbizinfo', gbiz_last_synced_at: '2026-11-01T00:00:00Z' }, 'consolidated'],
  ])('%s の人数区分は公的DB・手入力のときだけ残す', async (_label, provenance, want) => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ id: 4, name: 'X', employee_count: 100, employee_count_basis: 'consolidated', ...provenance }),
    }) as unknown as typeof fetch
    const got = await fetchCompanySummary(4)
    expect(got.employee_count_basis).toBe(want)
  })

  it('maps company detail fields for the side panel', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        id: 3,
        name: 'テスト株式会社',
        industry: 'IT',
        location: '東京',
        description: '概要',
        employee_count: 100,
        founded_year: 2000,
        website_url: 'https://example.com',
      }),
    }) as unknown as typeof fetch

    await expect(fetchCompanySummary(3)).resolves.toMatchObject({
      id: 3,
      name: 'テスト株式会社',
      industry: 'IT',
      location: '東京',
    })
  })

  it('throws on HTTP failure', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 404,
    }) as unknown as typeof fetch

    await expect(fetchCompanySummary(999)).rejects.toBeInstanceOf(CompanyDataFetchError)
  })
})
