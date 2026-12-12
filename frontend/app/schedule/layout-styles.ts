import { CONTENT_MAX_WIDTH, UI } from '@/lib/design/tokens'

export const scheduleFrameSx = {
  minHeight: '100vh',
  bgcolor: UI.paper,
  color: UI.ink,
  px: { xs: 1.5, sm: 3, lg: 4 },
  pt: { xs: 1, sm: 2 },
}

export const scheduleContentSx = {
  maxWidth: CONTENT_MAX_WIDTH,
  mx: 'auto',
}

export const scheduleUpcomingSx = {
  mb: { xs: 3.5, sm: 5 },
  bgcolor: UI.markTint,
  borderInlineStart: `3px solid ${UI.mark}`,
  px: { xs: 1.5, sm: 2.5 },
  py: { xs: 1.5, sm: 2 },
}

export const scheduleMonthLayoutSx = {
  display: 'grid',
  alignItems: 'start',
  gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'minmax(0, 2fr) minmax(0, 1fr)' },
  gap: { xs: 3, lg: 4 },
}
