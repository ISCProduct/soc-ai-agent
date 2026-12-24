import { z } from 'zod'
import { authService } from '@/lib/auth'
import { UserFacingApiError } from '@/lib/user-facing-error'

const resumeOption = z.object({ id: z.number(), filename: z.string(), created_at: z.string() })
const activeResumeShare = z.object({ id: z.number(), company_name: z.string(), filename: z.string(), shared_at: z.string() })

export type ResumeOption = z.infer<typeof resumeOption>
export type ResumeShareContext =
  | { company_id: number; application_id: number }
  | { company_id: number; scout_id: number }
export type ActiveResumeShare = z.infer<typeof activeResumeShare>

async function request<T>(path = '', init?: RequestInit): Promise<T> {
  const response = await fetch(`/api/bff/resume-shares${path}`, {
    ...init,
    cache: 'no-store',
    headers: {
      ...authService.getUserFetchHeaders(),
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
    },
  })
  if (!response.ok) {
    const body = await response.json().catch(() => null) as { message?: string; error?: string } | null
    throw new UserFacingApiError(body?.message || body?.error || '履歴書の共有情報を取得または更新できませんでした', response.status)
  }
  return response.status === 204 ? undefined as T : await response.json() as T
}

export const resumeSharing = {
  documents: async (signal: AbortSignal) => z.array(resumeOption).parse(await request('/documents', { signal })),
  list: async (signal: AbortSignal) => z.array(activeResumeShare).parse(await request('', { signal })),
  create: (context: ResumeShareContext, documentId: number) => request('', {
    method: 'POST',
    body: JSON.stringify({ ...context, resume_document_id: documentId }),
  }),
  revoke: (id: number) => request<void>(`/${id}`, { method: 'DELETE' }),
}
