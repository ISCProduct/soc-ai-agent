export const CATEGORIES = ['志望動機', '職務経験', '技術', 'カルチャーフィット', '強み・弱み', 'キャリアビジョン', 'その他']

export type Question = {
  id: number
  company_id: number
  position: string
  category: string
  question_text: string
  evaluation_intent: string | null
  priority: number
  is_required: boolean
  created_at: string
  updated_at: string
}

export type QuestionForm = {
  position: string
  category: string
  question_text: string
  evaluation_intent: string
  priority: number
  is_required: boolean
}

export type GeneratedQuestion = {
  category: string
  position: string
  question_text: string
  evaluation_intent?: string
  priority: number
  is_required: boolean
}

export const EMPTY_FORM: QuestionForm = {
  position: '',
  category: '志望動機',
  question_text: '',
  evaluation_intent: '',
  priority: 0,
  is_required: false,
}

/** 編集を開くときに、登録済みの質問をフォームの値にする */
export function questionToForm(q: Question): QuestionForm {
  return {
    position: q.position,
    category: q.category,
    question_text: q.question_text,
    evaluation_intent: q.evaluation_intent ?? '',
    priority: q.priority,
    is_required: q.is_required,
  }
}
