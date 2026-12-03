import { Box, Button, Container, Typography } from '@mui/material'
import { LP, GENKO_GRID, RISE, NO_MOTION, delay } from '../tokens'
import { LandingVisual } from '../LandingVisual'
import { ctaSx } from './LandingSection'

/**
 * 製品の事実だけ。**計測していない指標は載せない。**
 * 以前は「4万社から選定」と書いていたが、その件数の根拠がコード上に無かったので外した。
 * ここに書いてよいのは、実装を読めば確かめられることだけ。
 */
const FACTS = [
  {
    v: '5',
    unit: '観点',
    k: '論理性・具体性・主体性・コミュニケーション力・積極性・熱意で面接を講評',
  },
  {
    v: '5',
    unit: '分野',
    k: 'GitHub から Frontend / Backend / Infrastructure / Database / その他のスキルを算出',
  },
  {
    v: '2',
    unit: '往復',
    k: '面接は5トピックを順に聞き、1トピックあたり最大2往復',
  },
] as const

/** ファーストビュー。原稿用紙の地紋を敷く。 */
export function HeroSection() {
  return (
    <Box sx={{ position: 'relative', ...GENKO_GRID(28, LP.ruleSoft) }}>
      <Container maxWidth="lg" sx={{ px: { xs: 2.5, md: 5 }, py: { xs: 7, md: 12 } }}>
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: { xs: '1fr', md: '1.08fr 0.92fr' },
            gap: { xs: 6, md: 8 },
            alignItems: 'center',
          }}
        >
          <Box>
            <Typography
              component="p"
              sx={{
                display: 'inline-block',
                fontSize: 12,
                fontWeight: 700,
                letterSpacing: '.14em',
                color: LP.card,
                bgcolor: LP.seal,
                px: 1.5,
                py: 0.5,
                ...RISE,
                ...NO_MOTION,
              }}
            >
              専門学校・大学の学生のための就活AI
            </Typography>

            <Typography
              component="h1"
              sx={{
                mt: 3,
                fontSize: { xs: 33, sm: 44, md: 56 },
                fontWeight: 700,
                lineHeight: 1.42,
                letterSpacing: '.01em',
                ...RISE,
                ...delay(1),
                ...NO_MOTION,
              }}
            >
              何から始めればいいか
              <br />
              分からない就活を、
              <br />
              <Box
                component="span"
                sx={{
                  // 朱の傍線。日本語の強調は面で塗らず、脇に線を引く。
                  display: 'inline-block',
                  borderBottom: `4px solid ${LP.seal}`,
                  pb: 0.5,
                }}
              >
                最初の一歩から。
              </Box>
            </Typography>

            <Typography
              sx={{
                mt: 4,
                fontSize: { xs: 15, md: 16.5 },
                lineHeight: 2.2,
                color: LP.inkSoft,
                maxWidth: '30em',
                ...RISE,
                ...delay(2),
                ...NO_MOTION,
              }}
            >
              授業やアルバイト、制作課題の経験から、自己PRに書ける強みを整理します。
              面接は音声で何度でも練習でき、直すところが自分の言葉で返ってきます。
            </Typography>

            <Box
              sx={{
                mt: 4.5,
                display: 'flex',
                flexWrap: 'wrap',
                gap: 3,
                alignItems: 'center',
                ...RISE,
                ...delay(3),
                ...NO_MOTION,
              }}
            >
              <Button href="/login" disableElevation variant="contained" sx={ctaSx}>
                無料で診断を始める
              </Button>
              <Box
                component="a"
                href="#entrances"
                sx={{
                  fontSize: 14,
                  fontWeight: 700,
                  color: LP.ink,
                  textDecoration: 'none',
                  borderBottom: `1px solid ${LP.ink}`,
                  pb: 0.25,
                }}
              >
                企業・学校の方はこちら
              </Box>
            </Box>

            {/* 権威づけの代わりに製品の事実を置く。実績値は持っていないので使わない。 */}
            <Box
              sx={{
                mt: 6,
                display: 'grid',
                gridTemplateColumns: 'repeat(3, auto)',
                justifyContent: 'start',
                gap: { xs: 3, sm: 5 },
                ...RISE,
                ...delay(4),
                ...NO_MOTION,
              }}
            >
              {FACTS.map((f) => (
                <Box key={f.k} sx={{ borderTop: `2px solid ${LP.ink}`, pt: 1.5 }}>
                  <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 0.25 }}>
                    <Typography
                      sx={{
                        fontSize: { xs: 26, md: 32 },
                        fontWeight: 700,
                        lineHeight: 1,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {f.v}
                    </Typography>
                    <Typography sx={{ fontSize: 12, fontWeight: 700 }}>{f.unit}</Typography>
                  </Box>
                  <Typography
                    sx={{ fontSize: 11, color: LP.muted, mt: 1, maxWidth: '10em', lineHeight: 1.7 }}
                  >
                    {f.k}
                  </Typography>
                </Box>
              ))}
            </Box>
          </Box>

          <LandingVisual />
        </Box>
      </Container>
    </Box>
  )
}
