import { Box, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION, delay } from '../tokens'
import { LandingSection } from './LandingSection'

const PROBLEMS = [
  {
    who: '学生',
    quote: '自己PRに何を書けばいいか分からない',
    body: '授業の課題もアルバイトもやってきたのに、いざ書こうとすると「普通のことしかしていない」と思えてくる。',
  },
  {
    who: '学生',
    quote: '面接で答えがまとまらない',
    body: '練習相手がいない。先生に見てもらえるのは数回で、何が悪かったのかも分からないまま本番が来る。',
  },
  {
    who: '先生',
    quote: '誰が止まっているか、面談するまで分からない',
    body: '受け持ちの学生全員の進み具合を追いきれない。気づいたときには応募が止まっていることがある。',
  },
] as const

/** 課題提起。 */
export function IssueSection() {
  return (
    <LandingSection id="issue" label="課題" title="就活でつまずくのは、だいたい同じところです。">
      <Box sx={{ borderTop: `2px solid ${LP.ink}` }}>
        {PROBLEMS.map((p, i) => (
          <Box
            key={p.body}
            sx={{
              display: 'grid',
              gridTemplateColumns: { xs: '1fr', md: '4rem 1fr 1fr' },
              gap: { xs: 1.5, md: 4 },
              py: { xs: 3, md: 3.5 },
              borderBottom: `1px solid ${LP.rule}`,
              alignItems: 'baseline',
              ...RISE,
              ...delay(i),
              ...NO_MOTION,
            }}
          >
            <Typography
              sx={{
                fontSize: 12,
                fontWeight: 700,
                color: LP.seal,
                letterSpacing: '.1em',
              }}
            >
              {p.who}
            </Typography>
            <Typography
              sx={{ fontSize: { xs: 18, md: 20 }, fontWeight: 700, lineHeight: 1.7 }}
            >
              「{p.quote}」
            </Typography>
            <Typography sx={{ fontSize: 13.5, lineHeight: 2.1, color: LP.muted }}>
              {p.body}
            </Typography>
          </Box>
        ))}
      </Box>
    </LandingSection>
  )
}
