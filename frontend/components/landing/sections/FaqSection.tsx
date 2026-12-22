import { Box, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION, delay } from '../tokens'
import { LandingSection } from './LandingSection'

const FAQS = [
  {
    q: '利用にお金はかかりますか',
    a: '在校生の利用は学校の導入に含まれます。学生個人への課金はありません。',
  },
  {
    q: 'AIとの会話や面接の内容は、先生に見られますか',
    a: '就職指導のため、先生は担当学生の就活状況・スコアと、面接練習の録画を管理画面から確認できます。企業には、本人が公開に同意したスカウト情報や、応募・スカウト承諾時に本人が選んで共有した履歴書PDFが表示されます。',
  },
  {
    q: '面接練習にマイクは必要ですか',
    a: '音声で行うため、マイクのある端末が必要です。ブラウザだけで動き、アプリの導入は要りません。',
  },
  {
    q: '企業として求人を載せたいのですが',
    a: '企業ポータルからアカウントを作成し、求人を登録してください。学校へ掲載するには学校側の承認が必要です。',
  },
] as const

/** FAQ。 */
export function FaqSection() {
  return (
    <LandingSection id="faq" tinted label="よくある質問" title="よくあるご質問">
      <Box sx={{ maxWidth: 840, borderTop: `2px solid ${LP.ink}` }}>
        {FAQS.map((f, i) => (
          <Box
            key={f.q}
            sx={{
              py: { xs: 3, md: 3.5 },
              borderBottom: `1px solid ${LP.rule}`,
              display: 'grid',
              gridTemplateColumns: { xs: '1.5rem 1fr', md: '2rem 1fr' },
              columnGap: 2,
              ...RISE,
              ...delay(i),
              ...NO_MOTION,
            }}
          >
            <Typography
              aria-hidden
              sx={{ fontSize: 15, fontWeight: 700, color: LP.seal, lineHeight: 1.7 }}
            >
              問
            </Typography>
            <Box>
              <Typography
                component="h3"
                sx={{ fontSize: { xs: 16, md: 17 }, fontWeight: 700, lineHeight: 1.7 }}
              >
                {f.q}
              </Typography>
              <Typography sx={{ mt: 1.25, fontSize: 13.5, lineHeight: 2.15, color: LP.muted }}>
                {f.a}
              </Typography>
            </Box>
          </Box>
        ))}
      </Box>
    </LandingSection>
  )
}
