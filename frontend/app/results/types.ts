/**
 * マッチング結果ページ向けの共有型。
 */

/** 推薦への「合う／合わない」の判定 */
export type MatchFeedbackVerdict = 'fit' | 'unfit'

/** 希望への適合の段（SOCAIAGENT-850）。値が大きいほど上に並ぶ */
export type PreferenceTier = 1 | 2 | 3

/** 希望の1項目の判定。met=合う、unknown=企業の情報がなく確かめられない、unmet=合わない */
export interface PreferenceCheck {
  item: 'job' | 'industry' | 'location'
  status: 'met' | 'unknown' | 'unmet'
  text: string
}

/** 推薦を希望で並べたときの、本人の希望 */
export interface PreferenceSummary {
  job?: string
  industries: string[]
  prefectures: string[]
}

export interface CategoryScores {
  technical: number
  teamwork: number
  leadership: number
  creativity: number
  stability: number
  growth: number
  work_life: number
  challenge: number
  detail: number
  communication: number
}

export interface Company {
  id: string
  matchId?: number
  name: string
  industry: string
  /** 紐づく求人が無いときは未設定。比較表でだけ使う */
  jobTitle?: string
  location: string
  employees: string
  description: string
  matchScore: number
  /** matchScore の算出に使えた軸の数（0-10、#1124）。少ないほど根拠が薄い */
  matchedAxisCount?: number
  /** 本人の傾向と企業の重視点が大きく離れた軸が複数ある提案（SOCAIAGENT-670）。適合度は下げてある */
  isReference?: boolean
  /** 参考の理由（例:「参考: 技術志向・安定志向で、…」）。参考でなければ無い */
  fitNote?: string
  /** 本人が選んだ職種の募集がある企業（SOCAIAGENT-670）。適合度は加点してある */
  jobMatched?: boolean
  /** 本人の希望への適合の段（SOCAIAGENT-850）。3=希望に合う、2=確かめられない、1=条件外。希望で並べていなければ無い */
  preferenceTier?: PreferenceTier
  /** 「希望に合う理由」（項目ごとの判定と文）。希望で並べていなければ無い */
  preferenceChecks?: PreferenceCheck[]
  /** 本人の「合う／合わない」（SOCAIAGENT-670）。未回答は無い */
  feedback?: MatchFeedbackVerdict
  tags: string[]
  techStack: string[]
  categoryScores?: CategoryScores
  isFavorited?: boolean
  isApplied?: boolean
  applicationId?: number
}

export interface AnalysisScores {
  job: number
  interest: number
  aptitude: number
  future: number
}

export interface SuggestedRole {
  title: string
  reason: string
}

export interface SnackbarState {
  open: boolean
  message: string
  severity: 'success' | 'error'
  /** snackbar内に導線ボタンを出す場合の遷移先（例: 応募後の選考管理画面） */
  actionHref?: string
  actionLabel?: string
}

/** recommendations API の空レスポンス時に付く診断情報 */
export interface RecommendationsDiagnostics {
  user_score_count?: number
  active_company_count?: number
  weight_profile_count?: number
  /** 公開中なのに重視度プロファイルを持たない企業数（#1380。マッチング対象外） */
  companies_without_profile?: number
}
