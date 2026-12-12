import { Box, Button, Typography } from '@mui/material'
import { LP, RISE, NO_MOTION, delay } from '../tokens'
import { LandingSection } from './LandingSection'

const ENTRANCES = [
  {
    label: '学生',
    target: '専門学校・大学で就職活動をしている方',
    action: '無料で診断を始める',
    href: '/login',
    primary: true,
  },
  {
    label: '企業',
    target: '学生の採用を検討している企業の採用担当者',
    action: '企業ポータルへ',
    href: '/company-portal/sign-in',
    primary: false,
  },
  {
    label: '学校・教員',
    target: '導入校の先生・就職課の方',
    action: '管理画面へ',
    href: '/admin',
    primary: false,
  },
] as const

/** 3者の入口。 */
export function EntrancesSection() {
  return (
    <LandingSection id="entrances" label="ご利用の方" title="ご利用の方を選んでください。">
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', md: 'repeat(3, 1fr)' },
          gap: 0,
          borderTop: `2px solid ${LP.ink}`,
          borderLeft: { md: `1px solid ${LP.rule}` },
        }}
      >
        {ENTRANCES.map((e, i) => (
          <Box
            key={e.href}
            sx={{
              p: { xs: 3, md: 3.5 },
              display: 'flex',
              flexDirection: 'column',
              gap: 1.25,
              borderRight: { md: `1px solid ${LP.rule}` },
              borderBottom: `1px solid ${LP.rule}`,
              bgcolor: e.primary ? LP.card : 'transparent',
              ...RISE,
              ...delay(i),
              ...NO_MOTION,
            }}
          >
            {e.primary && (
              <Typography
                sx={{
                  alignSelf: 'start',
                  fontSize: 10.5,
                  fontWeight: 700,
                  letterSpacing: '.14em',
                  color: LP.card,
                  bgcolor: LP.seal,
                  px: 1,
                  py: 0.25,
                }}
              >
                在校生の方
              </Typography>
            )}
            <Typography component="h3" sx={{ fontSize: 21, fontWeight: 700 }}>
              {e.label}
            </Typography>
            <Typography
              sx={{ fontSize: 13, lineHeight: 2, color: LP.muted, flexGrow: 1 }}
            >
              {e.target}
            </Typography>
            <Button
              href={e.href}
              disableElevation
              variant={e.primary ? 'contained' : 'outlined'}
              sx={{
                mt: 1.5,
                borderRadius: 0,
                fontWeight: 700,
                fontSize: 14.5,
                py: 1.3,
                ...(e.primary
                  ? {
                      bgcolor: LP.primary,
                      color: LP.card,
                      boxShadow: `3px 3px 0 ${LP.ink}`,
                      '&:hover': { bgcolor: LP.primaryHover },
                    }
                  : {
                      borderColor: LP.ink,
                      color: LP.ink,
                      '&:hover': { bgcolor: LP.ink, color: LP.paper, borderColor: LP.ink },
                    }),
              }}
            >
              {e.action}
            </Button>
          </Box>
        ))}
      </Box>
    </LandingSection>
  )
}
