export type ScheduleEvent = {
  id: number
  user_id: number
  company_name: string
  stage: string
  title: string
  scheduled_at: string
  notes: string
  created_at: string
  updated_at: string
}

export type EventFormState = {
  company_name: string
  stage: string
  title: string
  scheduled_at: string
  notes: string
}
