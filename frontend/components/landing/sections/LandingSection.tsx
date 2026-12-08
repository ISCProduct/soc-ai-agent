import { Box, Container, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION } from '../tokens'

/**
 * 節の見出し。ラベルは md 以上で縦組みにして左の柱に立てる。
 * 英字の ALL-CAPS ラベルは使わない（題材を説明しないうえ、生成物に見える）。
 */
export function LandingSection({
  id,
  label,
  title,
  children,
  tinted,
}: {
  id: string
  label: string
  title: string
  children: React.ReactNode
  tinted?: boolean
}) {
  return (
    <Box
      component="section"
      id={id}
      sx={{
        bgcolor: tinted ? LP.card : 'transparent',
        borderTop: `1px solid ${LP.rule}`,
      }}
    >
      <Container maxWidth="lg" sx={{ px: { xs: 2.5, md: 5 }, py: { xs: 7, md: 12 } }}>
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: { xs: '1fr', md: '7.5rem 1fr' },
            gap: { xs: 3, md: 5 },
          }}
        >
          <Box sx={{ ...RISE, ...NO_MOTION }}>
            <Typography
              component="p"
              sx={{
                fontSize: 13,
                fontWeight: 700,
                color: LP.ink,
                letterSpacing: '.3em',
                // 縦組み。md 未満では横に倒す（狭い画面で縦組みは読みにくい）。
                writingMode: { xs: 'horizontal-tb', md: 'vertical-rl' },
                borderLeft: { md: `2px solid ${LP.seal}` },
                borderBottom: { xs: `2px solid ${LP.seal}`, md: 'none' },
                pl: { md: 1.5 },
                pb: { xs: 1, md: 0 },
                display: 'inline-block',
              }}
            >
              {label}
            </Typography>
          </Box>

          <Box sx={{ minWidth: 0 }}>
            <Typography
              component="h2"
              sx={{
                fontSize: { xs: 24, md: 34 },
                fontWeight: 700,
                lineHeight: 1.5,
                letterSpacing: '.01em',
                mb: { xs: 4, md: 6 },
                ...RISE,
                ...NO_MOTION,
              }}
            >
              {title}
            </Typography>
            {children}
          </Box>
        </Box>
      </Container>
    </Box>
  )
}

/** 主操作。角丸を使わない。 */
export const ctaSx = {
  borderRadius: 0,
  bgcolor: LP.primary,
  color: LP.card,
  fontSize: 16,
  fontWeight: 700,
  px: 4.5,
  py: 1.75,
  letterSpacing: '.04em',
  boxShadow: `4px 4px 0 ${LP.ink}`,
  transition: 'transform .18s, box-shadow .18s, background-color .18s',
  '&:hover': {
    bgcolor: LP.primaryHover,
    transform: 'translate(2px, 2px)',
    boxShadow: `2px 2px 0 ${LP.ink}`,
  },
  '@media (prefers-reduced-motion: reduce)': {
    transition: 'none',
    '&:hover': { transform: 'none' },
  },
} as const
