/**
 * 企業の会社概要の入力フォーム（/admin/companies/[id]/info）の状態（SOCAIAGENT-540）。
 * 以前は項目ごとに useState を持っていた（約30個）。1つの値と reducer にまとめ、
 * 「読み込んだ企業を入れる」「取得の結果を重ねる」を1か所で決める。
 */

export type CompanyInfoForm = {
  name: string
  description: string
  industry: string
  location: string
  websiteUrl: string
  /** 入力欄の文字のまま持つ（type="number" の TextField） */
  foundedYear: string
  employeeCount: string
  mainBusiness: string
  culture: string
  workStyle: string
  techStack: string
  welfareDetails: string
  sourceType: string
  sourceUrl: string
  dataStatus: string
  isProvisional: boolean
  infoFetchedAt: string | null
  techFetchedAt: string | null
  relationsFetchedAt: string | null
  lastModelUsed: string
  lastFetchConfidence: string
  /** AI の取得で使ったプロンプトの版。確定保存に送る。企業の読み込みでは変えない */
  promptVersion: string
}

export const INITIAL_COMPANY_INFO_FORM: CompanyInfoForm = {
  name: '',
  description: '',
  industry: '',
  location: '',
  websiteUrl: '',
  foundedYear: '',
  employeeCount: '',
  mainBusiness: '',
  culture: '',
  workStyle: '',
  techStack: '',
  welfareDetails: '',
  sourceType: 'manual',
  sourceUrl: '',
  dataStatus: 'draft',
  isProvisional: false,
  infoFetchedAt: null,
  techFetchedAt: null,
  relationsFetchedAt: null,
  lastModelUsed: '',
  lastFetchConfidence: '',
  promptVersion: '',
}

const str = (v: unknown): string => (typeof v === 'string' ? v : '')
const strOrNull = (v: unknown): string | null => (typeof v === 'string' && v ? v : null)

/**
 * 企業の API（GET /api/admin/companies/:id）の応答を、フォームの値にする。
 * 無い項目は空（出典は manual、掲載状態は draft）にする。プロンプトの版は応答に無いので含めない。
 */
export function companyInfoFromApi(data: Record<string, unknown>): Omit<CompanyInfoForm, 'promptVersion'> {
  return {
    name: str(data.name),
    description: str(data.description),
    industry: str(data.industry),
    location: str(data.location),
    websiteUrl: str(data.website_url),
    foundedYear: data.founded_year ? String(data.founded_year) : '',
    employeeCount: data.employee_count ? String(data.employee_count) : '',
    mainBusiness: str(data.main_business),
    culture: str(data.culture),
    workStyle: str(data.work_style),
    techStack: str(data.tech_stack),
    welfareDetails: str(data.welfare_details),
    sourceType: str(data.source_type) || 'manual',
    sourceUrl: str(data.source_url),
    dataStatus: str(data.data_status) || 'draft',
    isProvisional: Boolean(data.is_provisional),
    infoFetchedAt: strOrNull(data.info_fetched_at),
    techFetchedAt: strOrNull(data.tech_fetched_at),
    relationsFetchedAt: strOrNull(data.relations_fetched_at),
    lastModelUsed: str(data.last_model_used),
    lastFetchConfidence: str(data.last_fetch_confidence),
  }
}

/** 取得の結果（プレビュー・強制再取得・確定保存の応答）で上書きできる項目 */
export type InfoPayloadPatch = Partial<
  Pick<
    CompanyInfoForm,
    | 'description'
    | 'industry'
    | 'location'
    | 'websiteUrl'
    | 'foundedYear'
    | 'employeeCount'
    | 'mainBusiness'
    | 'culture'
    | 'workStyle'
    | 'techStack'
    | 'welfareDetails'
    | 'sourceType'
    | 'sourceUrl'
    | 'lastModelUsed'
    | 'lastFetchConfidence'
    | 'promptVersion'
  >
>

/**
 * 取得の結果のうち、フォームに重ねる項目。空の文字・0 の数値の項目は上書きしない。
 * プロンプトの版だけは、AI を使わない取得には版が無いので、空でも上書きする
 * （前回の AI のプレビューの版を、確定保存へ持ち越さないため）。
 */
export function infoPayloadPatch(data: Record<string, unknown>): InfoPayloadPatch {
  const patch: InfoPayloadPatch = {}
  const s = (key: string, field: Exclude<keyof InfoPayloadPatch, 'promptVersion'>) => {
    if (typeof data[key] === 'string' && data[key]) patch[field] = data[key] as string
  }
  const n = (key: string, field: 'foundedYear' | 'employeeCount') => {
    if (typeof data[key] === 'number' && data[key]) patch[field] = String(data[key])
  }
  s('description', 'description')
  s('industry', 'industry')
  s('location', 'location')
  s('website_url', 'websiteUrl')
  n('founded_year', 'foundedYear')
  n('employee_count', 'employeeCount')
  s('main_business', 'mainBusiness')
  s('culture', 'culture')
  s('work_style', 'workStyle')
  s('tech_stack', 'techStack')
  s('welfare_details', 'welfareDetails')
  s('source', 'sourceType')
  s('source_url', 'sourceUrl')
  s('model_used', 'lastModelUsed')
  s('confidence', 'lastFetchConfidence')
  patch.promptVersion = typeof data.prompt_version === 'string' ? data.prompt_version : ''
  return patch
}

export type CompanyInfoFormAction =
  | { [K in keyof CompanyInfoForm]: { type: 'set'; field: K; value: CompanyInfoForm[K] } }[keyof CompanyInfoForm]
  /** 企業を読み込んだ（読み直した）。プロンプトの版はそのまま残す */
  | { type: 'loaded'; data: Record<string, unknown> }
  /** 取得の結果を重ねる（infoPayloadPatch の決まりで） */
  | { type: 'payload'; data: Record<string, unknown> }

export function companyInfoFormReducer(state: CompanyInfoForm, action: CompanyInfoFormAction): CompanyInfoForm {
  switch (action.type) {
    case 'set':
      return { ...state, [action.field]: action.value }
    case 'loaded':
      return { ...state, ...companyInfoFromApi(action.data) }
    case 'payload':
      return { ...state, ...infoPayloadPatch(action.data) }
  }
}
