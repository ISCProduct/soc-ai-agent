'use client'

import Link from 'next/link'
import { useEffect, useState } from 'react'
import {
  Alert,
  Box,
  Chip,
  List,
  ListItemButton,
  ListItemText,
  Typography,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { getAdminSchoolAccess, toSchoolAccessErrorMessage } from '@/lib/admin/school-access'
import { visibleAdminNav } from '@/lib/admin/nav'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { StudentsNeedingAttention } from '@/components/admin/StudentsNeedingAttention'
import { JobHuntingStatusSummary } from '@/components/admin/JobHuntingStatusSummary'
import { InterviewVideoRetentionCard } from '@/components/admin/InterviewVideoRetentionCard'

type HubCard = {
  title: string
  description: string
  href: string
  cta: string
  chip?: string | null
}

// サイドバーと同じ項目なので、就活状況・対応が必要な学生より目立たない一覧で出す（SOCAIAGENT-679）。
function HubSection({
  heading,
  cards,
}: {
  heading: string
  cards: HubCard[]
}) {
  if (cards.length === 0) return null
  return (
    <Box component="section" aria-label={heading} sx={{ mb: 3 }}>
      <Typography variant="subtitle1" component="h3" fontWeight={700} sx={{ mb: 1 }}>
        {heading}
      </Typography>
      <List disablePadding sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        {cards.map((card, i) => (
          <ListItemButton
            key={card.href + card.title}
            component={Link}
            href={card.href}
            divider={i < cards.length - 1}
            sx={{ minHeight: 44 }}
          >
            <ListItemText
              primary={card.title}
              secondary={card.description}
              slotProps={{ primary: { fontWeight: 600 }, secondary: { color: 'text.secondary' } }}
            />
            {card.chip != null && <Chip label={card.chip} size="small" sx={{ ml: 1, flexShrink: 0 }} />}
          </ListItemButton>
        ))}
      </List>
    </Box>
  )
}

export default function PageContent() {
  const [companyCount, setCompanyCount] = useState<number | null>(null)
  const [restricted, setRestricted] = useState<boolean | null>(null)
  const [accessError, setAccessError] = useState<string | null>(null)
  const [isAdmin, setIsAdmin] = useState<boolean | null>(null)

  useEffect(() => {
    const user = authService.getStoredUser()
    // 管理者に加えて職員（教員・キャリア担当）も管理エリアに入れる。
    if (!user?.is_admin && !user?.is_staff) {
      window.location.href = '/'
    }
    setIsAdmin(user?.is_admin === true)
  }, [])

  useEffect(() => {
    const load = async () => {
      try {
        const access = await getAdminSchoolAccess()
        setRestricted(access.restricted)
      } catch (error: unknown) {
        setAccessError(toSchoolAccessErrorMessage(error))
        setRestricted(true)
      }
      try {
        const companiesRes = await fetch('/api/admin/companies', {
          headers: authService.getAdminFetchHeaders(),
        })
        const companiesData = await companiesRes.json()
        setCompanyCount(companiesData?.companies?.length ?? 0)
      } catch {
        setCompanyCount(null)
      }
    }
    void load()
  }, [])

  const isPlatform = restricted === false
  const title = isPlatform ? 'システム管理メニュー' : '学校運営・教員メニュー'
  const description = isPlatform
    ? 'プラットフォーム横断の設定・監視・バッチ操作を行います。'
    : '担当校の学生対応と学校運営（企業・求人・選考）を行います。'

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader title={title} description={description} backHref="/" />

      {accessError && (
        <Alert severity="warning" sx={{ mb: 2 }}>
          {accessError}
        </Alert>
      )}

      {restricted === null && !accessError && (
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          権限を確認しています…
        </Typography>
      )}

      {/* 教員の入口は「就活状況 → 対応が必要な学生 → メニュー」の順（school-career-ui-design §5 / SOCAIAGENT-679） */}
      <JobHuntingStatusSummary />
      <StudentsNeedingAttention />
      <InterviewVideoRetentionCard />

      <Typography variant="h6" component="h2" sx={{ mt: 1, mb: 1.5 }}>
        メニュー
      </Typography>
      {visibleAdminNav(restricted === null ? null : isPlatform, isAdmin).map((group) => (
        <HubSection
          key={group.heading}
          heading={group.heading}
          cards={group.items.map((item) => ({
            ...item,
            // 企業情報だけ登録数を添える。読み込み中は件数の代わりにその旨を出す。
            chip:
              item.href === '/admin/companies'
                ? companyCount === null
                  ? '読み込み中'
                  : `登録数 ${companyCount}`
                : null,
          }))}
        />
      ))}
    </PageContainer>
  )
}
