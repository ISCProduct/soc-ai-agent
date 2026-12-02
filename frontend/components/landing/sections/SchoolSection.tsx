import { Box, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION, delay } from '../tokens'
import { LandingSection } from './LandingSection'

/**
 * 専門学校・大学での使われ方。他の就活サービスに置き換えられない部分を書く。
 * いずれも実装にある挙動（GitHubスキルスコア / 教員の就活状況確認 /
 * 企業の掲載審査）に対応させること。無い機能を書かない。
 */
const SCHOOL_TIES = [
  {
    title: '制作課題が実績になる',
    body: 'GitHub をつなぐと、授業や個人制作で使ってきた言語とリポジトリから技術スキルが出ます。アルバイト以外に書くことがない、という状態になりません。',
  },
  {
    title: '先生が、進み具合を把握できる',
    body: '先生は受け持ちの学生の応募状況と、面接練習の進み具合（回数・最終実施日・スコア）を一覧で見られます。適合度の低い応募は「要フォローの応募」として分かるので、面談の前に話す材料が用意できます。',
  },
  {
    title: '学校への求人掲載は、学校の承認を通す',
    body: '企業が学校へ求人を掲載するには、学校側の承認が必要です。承認した求人は管理画面でまとめて確認できます。なお適合企業の算出は公開中の企業を対象にするため、まだ承認していない企業も候補として出ます。',
  },
] as const

/** 専門学校・大学ならでは。 */
export function SchoolSection() {
  return (
    <LandingSection
      id="school"
      label="学校との関わり"
      title="授業も、制作課題も、就職の材料になります。"
    >
      <Box sx={{ borderTop: `2px solid ${LP.ink}` }}>
        {SCHOOL_TIES.map((t, i) => (
          <Box
            key={t.title}
            sx={{
              display: 'grid',
              gridTemplateColumns: { xs: '1fr', md: '12rem 1fr' },
              gap: { xs: 1, md: 4 },
              py: { xs: 3, md: 3.5 },
              borderBottom: `1px solid ${LP.rule}`,
              ...RISE,
              ...delay(i),
              ...NO_MOTION,
            }}
          >
            <Typography sx={{ fontSize: 15, fontWeight: 700, lineHeight: 1.7 }}>
              {t.title}
            </Typography>
            <Typography sx={{ fontSize: 13.5, lineHeight: 2.15, color: LP.muted }}>
              {t.body}
            </Typography>
          </Box>
        ))}
      </Box>
    </LandingSection>
  )
}
