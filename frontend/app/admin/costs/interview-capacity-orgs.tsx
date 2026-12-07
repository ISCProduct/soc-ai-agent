export type InterviewCapacityOrg = {
  organization_id: number
  organization_name: string
  active: number
}

/** 「面接 同時数」カードの学校別の現在数（上位N校）。学校上限があれば「n / 上限」で出す (SOCAIAGENT-823) */
export function InterviewCapacityOrgs({
  orgs,
  orgLimit,
}: {
  orgs?: InterviewCapacityOrg[]
  orgLimit?: number
}) {
  if (!orgs || orgs.length === 0) return null
  return (
    <ul aria-label="学校別の面接同時数" className="mt-2 space-y-0.5 text-xs">
      {orgs.map((o) => {
        const full = !!orgLimit && orgLimit > 0 && o.active >= orgLimit
        return (
          <li key={o.organization_id} className="flex justify-between gap-2">
            <span className="truncate">{o.organization_name || `組織ID ${o.organization_id}`}</span>
            <span className={full ? 'font-semibold text-destructive' : undefined}>
              {o.active}
              {orgLimit && orgLimit > 0 ? ` / ${orgLimit}` : ''}
              {full ? '（満員）' : ''}
            </span>
          </li>
        )
      })}
    </ul>
  )
}
