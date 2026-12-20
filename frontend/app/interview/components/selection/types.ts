import type { Dispatch, SetStateAction } from 'react'
import type { User } from '@/lib/auth'
import type { InterviewCompany, Position } from '../../types'
import type { CompanyJobPosition, InterviewStage } from '../../interviewStage'

export interface CompanyHints {
  style_tags: string[]
  top_questions: string[]
  company_brief?: string
}

export interface SelectionScreenProps {
  user: User
  onBack: () => void
  interviewCompany: InterviewCompany | null
  setInterviewCompany: Dispatch<SetStateAction<InterviewCompany | null>>
  companySourceTab: 'db' | 'web'
  setCompanySourceTab: Dispatch<SetStateAction<'db' | 'web'>>
  companySearch: string
  setCompanySearch: Dispatch<SetStateAction<string>>
  allCompanies: InterviewCompany[]
  setAllCompanies: Dispatch<SetStateAction<InterviewCompany[]>>
  companiesLoading: boolean
  companiesLoadError: string | null
  onRetryCompaniesLoad: () => void
  /** 検索語で企業一覧を取る。同じ語の取得は共有される（SOCAIAGENT-1032） */
  loadCompanies: (term: string) => Promise<InterviewCompany[]>
  webSearchError: string | null
  onRetryWebSearch: () => void
  webSearchResults: { name: string; description: string }[]
  setWebSearchResults: Dispatch<SetStateAction<{ name: string; description: string }[]>>
  webSearchLoading: boolean
  positionCategory: 'general' | 'sier'
  setPositionCategory: Dispatch<SetStateAction<'general' | 'sier'>>
  selectedPosition: Position
  setSelectedPosition: Dispatch<SetStateAction<Position>>
  companyHints: CompanyHints | null
  hintsLoading: boolean
  hintsError?: string | null
  onRetryHints?: () => void
  questionDurationSeconds: number
  onStartInterview: () => void
  /** 選んだ企業の公開中の募集職種（SOCAIAGENT-853）。無ければ従来の候補だけ */
  companyPositions?: CompanyJobPosition[]
  /** 面接の段階。'' は指定なし（従来どおりの質問） */
  interviewStage?: InterviewStage | ''
  setInterviewStage?: (stage: InterviewStage | '') => void
  /** 募集職種・予定の取得に失敗したか（正常な0件とは別）。失敗しても手で選べる */
  companyPositionsError?: boolean
  onRetryCompanyPositions?: () => void
  scheduleError?: boolean
  onRetrySchedule?: () => void
}
