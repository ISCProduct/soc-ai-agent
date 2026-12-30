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
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import type { AdminSchoolAccess, SchoolAccessResolution, SchoolScope } from '@/lib/admin/school-access'
import { visibleAdminNav } from '@/lib/admin/nav'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { StudentsNeedingAttention } from '@/components/admin/StudentsNeedingAttention'
import { JobHuntingStatusSummary } from '@/components/admin/JobHuntingStatusSummary'
import { InterviewVideoRetentionCard } from '@/components/admin/InterviewVideoRetentionCard'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'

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
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent isAdmin={user.is_admin === true} /> : null
}

function AuthorizedPageContent({ isAdmin }: { isAdmin: boolean }) {
  const [companyCount, setCompanyCount] = useState<number | null>(null)
  const [restricted, setRestricted] = useState<boolean | null>(null)
  const [accessError, setAccessError] = useState<string | null>(null)
  // 就活状況・対応が必要な学生を数える学校（SOCAIAGENT-1054）。学校アクセスの取得は SchoolFilterSelect が行う。
  const [access, setAccess] = useState<AdminSchoolAccess | null>(null)
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)

  const onSchoolResolved = (result: SchoolAccessResolution) => {
    if (result.ok) {
      setAccess(result.access)
      setRestricted(result.access.restricted)
    } else {
      setAccessError(result.error)
      setRestricted(true)
    }
  }

  useEffect(() => {
    const load = async () => {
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
  // 学校の解決前は undefined（カードは取得しない）
  const scope: SchoolScope = !access
    ? undefined
    : access.restricted && access.schools.length === 0
      ? 'none'
      : schoolId ?? (access.restricted ? undefined : 'all')
  const scopeName = typeof scope === 'number'
    ? access?.schools.find((s) => s.id === scope)?.name
    : scope === 'all' ? '全学校' : undefined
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
      {/* 学校アクセスの取得に失敗したときは上の警告だけを出し、カードは取得しない */}
      {!accessError && (
        <>
          <Box
            sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 1.5, mb: 1 }}
          >
            <SchoolFilterSelect value={schoolId} onChange={setSchoolId} onResolved={onSchoolResolved} />
            {scopeName && (
              <Typography variant="body2" color="text.secondary">{`対象: ${scopeName}`}</Typography>
            )}
          </Box>
          <JobHuntingStatusSummary schoolId={scope} />
          <StudentsNeedingAttention schoolId={scope} />
        </>
      )}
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
