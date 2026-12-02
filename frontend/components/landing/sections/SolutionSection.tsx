import { Box, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION, delay } from '../tokens'
import { LandingSection } from './LandingSection'

/** 課題への対応。機能名の羅列にせず「どの課題にどう効くか」で並べる。 */
const SOLUTIONS = [
  {
    n: '一',
    title: '授業やアルバイトの経験から、自分の強みを整理する',
    forWhom: '自己PRに何を書けばいいか分からない',
    body: 'AIとの対話で、やってきたことを掘り下げます。出てくるのは「協調性がある」のような言葉ではなく、どの経験がどの強みの根拠になるかという並びです。自己PRにそのまま使えます。',
  },
  {
    n: '二',
    title: '制作課題のコードから、技術の実績を出す',
    forWhom: '実務経験がないから書くことがない',
    body: 'GitHub をつなぐと、使ってきた言語とリポジトリから Frontend / Backend / Infrastructure / Database / その他のスキルが出ます。授業や個人制作が、そのまま応募の材料になります。',
  },
  {
    n: '三',
    title: '合う企業が、合う理由つきで出る',
    forWhom: '求人サイトを眺めて終わってしまう',
    body: '整理した強みと、企業が求める人物像を突き合わせます。「なぜ合うのか」が文章で付くので、志望動機を書くときの材料になります。',
  },
  {
    n: '四',
    title: 'ESは、指定した文字数に収まる形まで直す',
    forWhom: '書いたものが長すぎる・薄い',
    body: '職務経歴書のレビューと、ESの添削・リライト。設問の文字数を入力すると、その範囲に収まるよう整えます（未入力のときは元の文章の長さを基準にします）。',
  },
] as const

/** 解決策。節は漢数字で送る。 */
export function SolutionSection() {
  return (
    <LandingSection id="solution" tinted label="できること" title="自己PRが書けないときも、面接で答えがまとまらないときも。">
      <Box sx={{ borderTop: `2px solid ${LP.ink}` }}>
        {SOLUTIONS.map((s, i) => (
          <Box
            key={s.n}
            sx={{
              display: 'grid',
              gridTemplateColumns: { xs: '2.5rem 1fr', md: '3.5rem 1.05fr 1fr' },
              columnGap: { xs: 2, md: 4 },
              rowGap: 1.5,
              py: { xs: 3.5, md: 4.5 },
              borderBottom: `1px solid ${LP.rule}`,
              ...RISE,
              ...delay(i),
              ...NO_MOTION,
            }}
          >
            <Typography
              aria-hidden
              sx={{
                fontSize: { xs: 26, md: 34 },
                fontWeight: 700,
                lineHeight: 1,
                color: LP.seal,
                gridRow: { xs: 'span 2', md: 'auto' },
              }}
            >
              {s.n}
            </Typography>
            <Box>
              <Typography
                component="h3"
                sx={{ fontSize: { xs: 18, md: 21 }, fontWeight: 700, lineHeight: 1.65 }}
              >
                {s.title}
              </Typography>
              <Typography
                sx={{
                  mt: 1.5,
                  fontSize: 12,
                  color: LP.muted,
                  borderLeft: `2px solid ${LP.rule}`,
                  pl: 1.25,
                  lineHeight: 1.8,
                }}
              >
                「{s.forWhom}」に効きます
              </Typography>
            </Box>
            <Typography
              sx={{
                fontSize: 13.5,
                lineHeight: 2.15,
                color: LP.inkSoft,
                gridColumn: { xs: '2', md: 'auto' },
              }}
            >
              {s.body}
            </Typography>
          </Box>
        ))}
      </Box>
    </LandingSection>
  )
}
