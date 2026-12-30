'use client'

import { useEffect, useEffectEvent, useState } from 'react'
import { MenuItem, TextField } from '@mui/material'
import {
  getAdminSchoolAccess,
  toSchoolAccessErrorMessage,
  type AdminSchoolAccess,
  type SchoolAccessResolution,
} from '@/lib/admin/school-access'

interface SchoolFilterSelectProps {
  value: number | undefined
  onChange: (schoolId: number | undefined) => void
  /**
   * 学校アクセスの解決が終わったときに一度だけ呼ばれる(#1157)。
   * schoolScope が必須のAPIは、解決前に呼ぶと school_id 未指定で 400 になるため、
   * 呼び出し側が初回ロードを待たせるのに使う。
   */
  onResolved?: (result: SchoolAccessResolution) => void
}

// 学校ごとの絞り込みUI(#798)。
// 担当校が1校のみの管理者には表示せず自動適用、複数校ならドロップダウン、
// システム管理者(未割当)には「全学校」を含むドロップダウンを表示する。
export function SchoolFilterSelect({ value, onChange, onResolved }: SchoolFilterSelectProps) {
  const [access, setAccess] = useState<AdminSchoolAccess | null>(null)
  const notifyResolved = useEffectEvent((access: AdminSchoolAccess) => {
    // 初期値（URL の school_id など）は選べる学校に含まれるときだけ使う。含まれなければ
    // 担当校のある管理者は1校目、システム管理者は全学校にする（SOCAIAGENT-1054）。
    if (value === undefined || !access.schools.some((s) => s.id === value)) {
      const fallback = access.restricted ? access.schools[0]?.id : undefined
      if (fallback !== value) onChange(fallback)
    }
    onResolved?.({ ok: true, access })
  })
  const notifyFailed = useEffectEvent((error: unknown) => {
    onResolved?.({ ok: false, error: toSchoolAccessErrorMessage(error) })
  })

  useEffect(() => {
    let cancelled = false
    void getAdminSchoolAccess().then(
      (result) => {
        if (cancelled) return
        setAccess(result)
        notifyResolved(result)
      },
      (error: unknown) => {
        if (!cancelled) notifyFailed(error)
      },
    )
    return () => {
      cancelled = true
    }
  }, [])

  if (!access || (access.restricted && access.schools.length <= 1)) {
    return null
  }
  const { restricted, schools } = access

  return (
    <TextField
      select
      label="学校"
      value={value ?? ''}
      onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))}
      size="small"
      // 固定幅 200px は狭幅で画面外へ押し出す原因になる。
      // 狭幅では幅いっぱい、md以上でだけ固定幅にする(#UI監査 R4)。
      sx={{ minWidth: { xs: 0, md: 200 }, width: { xs: '100%', md: 'auto' } }}
    >
      {!restricted && <MenuItem value="">全学校</MenuItem>}
      {schools.map((school) => (
        <MenuItem key={school.id} value={school.id}>
          {school.name}
        </MenuItem>
      ))}
    </TextField>
  )
}
