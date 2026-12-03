import {
  companyInfoFormReducer,
  companyInfoFromApi,
  INITIAL_COMPANY_INFO_FORM,
  infoPayloadPatch,
} from '@/lib/admin/company-info-form'

// SOCAIAGENT-540: 会社概要のフォームの reducer
describe('companyInfoFromApi', () => {
  it('無い項目は空にし、出典は manual・掲載状態は draft・暫定は false にする', () => {
    const form = companyInfoFromApi({})
    // プロンプトの版は企業の応答に無いので、含めない（読み込みで消さない）
    expect('promptVersion' in form).toBe(false)
    expect({ ...form, promptVersion: '' }).toEqual(INITIAL_COMPANY_INFO_FORM)
  })

  it('数値は入力欄の文字にし、0 は空にする。取得日時が空なら null', () => {
    const form = companyInfoFromApi({ founded_year: 2001, employee_count: 0, info_fetched_at: '', tech_fetched_at: '2026-11-01T00:00:00Z', is_provisional: true })
    expect(form.foundedYear).toBe('2001')
    expect(form.employeeCount).toBe('')
    expect(form.infoFetchedAt).toBeNull()
    expect(form.techFetchedAt).toBe('2026-11-01T00:00:00Z')
    expect(form.isProvisional).toBe(true)
  })
})

describe('infoPayloadPatch', () => {
  it('空の文字・0 の数値の項目は含めない。プロンプトの版は無ければ空で含める', () => {
    expect(infoPayloadPatch({ description: '', location: '東京都', founded_year: 0, employee_count: 30, source: 'web_search' })).toEqual({
      location: '東京都',
      employeeCount: '30',
      sourceType: 'web_search',
      promptVersion: '',
    })
  })
})

describe('companyInfoFormReducer', () => {
  it('set は1つの項目だけを変える', () => {
    const next = companyInfoFormReducer(INITIAL_COMPANY_INFO_FORM, { type: 'set', field: 'location', value: '大阪府' })
    expect(next).toEqual({ ...INITIAL_COMPANY_INFO_FORM, location: '大阪府' })
  })

  it('loaded は企業の値で置き換え、プロンプトの版は残す', () => {
    const before = { ...INITIAL_COMPANY_INFO_FORM, promptVersion: 'company-t1', location: '古い所在地' }
    const next = companyInfoFormReducer(before, { type: 'loaded', data: { name: 'A社' } })
    expect(next.name).toBe('A社')
    expect(next.location).toBe('')
    expect(next.promptVersion).toBe('company-t1')
  })

  it('payload は取得の結果を重ね、空の項目は今の値を残す。版は空でも上書きする', () => {
    const before = { ...INITIAL_COMPANY_INFO_FORM, location: '東京都', description: '前の概要', promptVersion: 'company-t1' }
    const next = companyInfoFormReducer(before, { type: 'payload', data: { description: '新しい概要', location: '' } })
    expect(next.description).toBe('新しい概要')
    expect(next.location).toBe('東京都')
    expect(next.promptVersion).toBe('')
  })
})
