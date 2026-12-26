/** Realtime の response.done が、完了せずに終わったか。発話本文は見ない。 */
export function realtimeOutputCutOff(event: {
  type?: string
  response?: { status?: string; status_details?: { reason?: string } | null } | null
}): boolean {
  if (event.type !== 'response.done') return false
  return event.response?.status !== 'completed'
}
