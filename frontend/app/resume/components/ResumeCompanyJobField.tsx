'use client'

import { useEffect, useState } from 'react'
import { Autocomplete, Box, TextField, Tooltip } from '@mui/material'
import { z } from 'zod'
import { focusRingSx, UI } from '@/lib/design/tokens'

const positionsSchema = z.object({
  positions: z.array(z.object({ title: z.string().trim(), description: z.string().nullish() }))
    .nullable()
    .transform((positions) => positions?.filter(({ title }) => title !== '') ?? []),
})
const responseSchema = z.union([positionsSchema, z.object({ data: positionsSchema }).transform(({ data }) => data)])
type JobPositions = z.infer<typeof positionsSchema>['positions']

type JobLoad =
  | { status: 'loading' | 'error' }
  | { status: 'loaded'; positions: JobPositions }

type ResumeCompanyJobFieldProps = {
  companyId?: number
  jobTitle: string
  onChange: (value: string) => void
}

/** 企業で募集中の職種を候補に出す。候補が無くても応募職種は入力できる。 */
export function ResumeCompanyJobField({ companyId, jobTitle, onChange }: ResumeCompanyJobFieldProps) {
  const [load, setLoad] = useState<JobLoad>({ status: 'loading' })

  useEffect(() => {
    if (!companyId) return
    const controller = new AbortController()

    async function loadPositions() {
      try {
        const response = await fetch(`/api/companies/${companyId}/job-positions`, { signal: controller.signal })
        if (!response.ok) throw new Error('募集職種の取得に失敗')
        const { positions } = responseSchema.parse(await response.json())
        if (!controller.signal.aborted) setLoad({ status: 'loaded', positions })
      } catch {
        if (!controller.signal.aborted) setLoad({ status: 'error' })
      }
    }

    void loadPositions()
    return () => controller.abort()
  }, [companyId])

  const loading = Boolean(companyId) && load.status === 'loading'
  const positions = load.status === 'loaded' ? load.positions : []
  const jobOptions = [...new Set(positions.map(({ title }) => title))]
  const matches = positions.filter(({ title }) => title === jobTitle.trim())
  const description = matches.length === 1 ? matches[0].description?.trim() : undefined

  return (
    <Autocomplete
      freeSolo
      options={jobOptions}
      inputValue={jobTitle}
      onInputChange={(_, value) => onChange(value)}
      forcePopupIcon={jobOptions.length > 0}
      openText="募集職種を表示"
      closeText="募集職種を閉じる"
      clearText="応募職種をクリア"
      loading={loading}
      loadingText="募集職種を取得しています"
      renderInput={(params) => (
        <TextField
          {...params}
          inputProps={{ ...params.inputProps, 'aria-busy': loading }}
          label="応募職種"
          placeholder="職種を選ぶか入力（任意）"
          helperText={description ? (
            <Tooltip title={description} describeChild slotProps={{ tooltip: { sx: { whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' } } }}>
              <Box
                component="span"
                tabIndex={0}
                sx={{
                  display: '-webkit-box',
                  WebkitBoxOrient: 'vertical',
                  WebkitLineClamp: 2,
                  overflow: 'hidden',
                  overflowWrap: 'anywhere',
                  whiteSpace: 'pre-line',
                  fontWeight: 400,
                  color: UI.inkSoft,
                  '&:focus-visible': focusRingSx(),
                }}
              >
                {description}
              </Box>
            </Tooltip>
          ) : loading ? (
            <span role="status">募集職種を取得しています</span>
          ) : load.status === 'error' ? (
            <span role="status">募集職種を取得できませんでした。応募職種は入力できます。</span>
          ) : undefined}
        />
      )}
    />
  )
}
