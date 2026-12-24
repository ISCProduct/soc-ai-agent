/**
 * Shared types for the interview feature.
 */

export type Utterance = {
  role: 'user' | 'ai'
  text: string
}

export type InterviewCompany = {
  id: number
  name: string
  name_reading?: string
  description?: string
  main_business?: string
  industry?: string
  location?: string
  employee_count?: number
  culture?: string
  work_style?: string
  welfare_details?: string
  /**
   * 企業名の入力中にできた仮選択（まだ登録企業に解決しておらず、確定もしていない）。
   * 選択画面ではこの間、面接傾向のヒントを読みに行かない（SOCAIAGENT-1030）。
   */
  provisional?: boolean
}

export type Position = {
  id: string
  title: string
  department: string
  icon: string
  questions: number
  category: 'general' | 'sier'
}

export type InterviewStatus = 'selection' | 'lobby' | 'connecting' | 'connected' | 'error' | 'finished'
