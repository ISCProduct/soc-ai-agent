'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams, useRouter } from 'next/navigation'
import { Box, Button, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { getResultsPathOrChat } from '@/lib/results-navigation'
import { AssessmentApiError, assessmentApi, type AssessmentResult } from '@/lib/assessments'

export default function PageContent() {
  const { sessionId } = useParams<{ sessionId: string }>()
  const router = useRouter()
  const [result, setResult] = useState<AssessmentResult | null>(null)
  const [error, setError] = useState<{ message: string; retryable: boolean } | null>(null)
  const requestId = useRef(0)

  const load = useCallback(async () => {
    const id = ++requestId.current
    setResult(null)
    setError(null)
    try {
      const data = await assessmentApi<AssessmentResult>(`/sessions/${sessionId}/result`)
      if (id === requestId.current) setResult(data)
    } catch (e) {
      if (id !== requestId.current) return
      const missing = e instanceof AssessmentApiError && e.status === 404
      setError({
        message: missing ? 'この結果は見つかりませんでした。まだ提出していない可能性があります' : '結果を読み込めませんでした',
        retryable: !missing,
      })
    }
  }, [sessionId])

  useEffect(() => {
    void load()
    return () => { ++requestId.current }
  }, [load])

  return (
    <Box sx={{ maxWidth: 720, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <Typography variant="h5" component="h1" fontWeight="bold" mb={1}>
        {result ? `${result.title}の結果` : '適性検査の結果'}
      </Typography>

      {error ? (
        <ErrorState title={error.message} onRetry={error.retryable ? () => void load() : undefined} />
      ) : !result ? (
        <ListSkeleton rows={3} label="結果を読み込み中" />
      ) : (
        <>
          <Typography variant="body2" color="text.secondary" mb={2}>
            数値は0〜100で、あなたの回答から計算した傾向の強さです。高い・低いに良し悪しはなく、他の人との順位でもありません。
          </Typography>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Stack spacing={1.5} component="ul" sx={{ listStyle: 'none', p: 0, m: 0 }} aria-label="カテゴリ別の傾向">
              {result.scores.map((s) => (
                <Box component="li" key={s.category}>
                  <Stack direction="row" justifyContent="space-between">
                    <Typography variant="body2">{s.category}</Typography>
                    <Typography variant="body2" fontWeight="bold">
                      {Math.round(s.score)}
                    </Typography>
                  </Stack>
                  <LinearProgress
                    variant="determinate"
                    value={Math.min(100, Math.max(0, s.score))}
                    aria-label={`${s.category} ${Math.round(s.score)} / 100`}
                    sx={{ height: 8, borderRadius: 4 }}
                  />
                </Box>
              ))}
            </Stack>
          </Paper>

          <Paper variant="outlined" sx={{ p: 2, mt: 3 }} component="section" aria-labelledby="assessment-usage">
            <Typography id="assessment-usage" variant="h6" component="h2" fontWeight="bold" mb={1}>
              この結果の使われ方
            </Typography>
            {result.scope === 'school' ? (
              <Typography variant="body2" component="ul" sx={{ pl: 2, m: 0, '& li': { mb: 0.5 } }}>
                <li>学校が用意した検査です。おすすめ企業の計算には使われません。</li>
                <li>学校の先生には、受検したかどうかと、傾向の強い項目名が見えます。点数は見えません。</li>
                <li>この検査は1回ごとの記録です。合否の判定や、他の学生との比較には使いません。</li>
              </Typography>
            ) : (
              <Typography variant="body2" component="ul" sx={{ pl: 2, m: 0, '& li': { mb: 0.5 } }}>
                <li>AI相談（チャット診断）で分かった傾向と合わせて、おすすめ企業のマッチングに使います。</li>
                <li>AI相談をまだ終えていない場合は、終えた時点でマッチングに反映されます。</li>
                <li>この検査は1回ごとの記録です。合否の判定や、他の学生との比較には使いません。</li>
              </Typography>
            )}
          </Paper>

          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} mt={3}>
            {result.scope !== 'school' && (
              <Button variant="contained" onClick={() => router.push(getResultsPathOrChat())}>
                マッチング結果を見る
              </Button>
            )}
            <Button variant={result.scope === 'school' ? 'contained' : 'outlined'} onClick={() => router.push('/assessments')}>
              検査の一覧へ戻る
            </Button>
          </Stack>
        </>
      )}
      <BottomNavSpacer />
    </Box>
  )
}
