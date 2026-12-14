'use client'

import { FormEvent, MouseEvent, useCallback, useEffect, useRef, useState } from 'react'
import NextLink from 'next/link'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  Alert,
  Box,
  Button,
  Card,
  CardActionArea,
  CardActions,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  MenuItem,
  Stack,
  Tab,
  Tabs,
  TextField,
  Typography,
} from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { ScoutHistoryContent } from '@/components/company-portal/ScoutHistoryContent'
import { SendScoutDialog } from '@/components/company-portal/SendScoutDialog'
import { TabPanel, tabA11yProps } from '@/components/common/TabPanel'
import { companyAuthService } from '@/lib/company/auth'
import { scoutMark } from '@/lib/company/marks'
import {
  companyStudentService,
  StudentFilters,
  StudentListItem,
} from '@/lib/company/students'

type IndustryOption = { id: number; name: string; level: number }

type StudentsTab = 'search' | 'history'
const TAB_ID_PREFIX = 'company-students'

const PAGE_SIZE = 20

/** 検索フォームの条件。入力欄の値をそのまま持つ（空文字 = 指定なし）。 */
type SearchConditions = {
  industryId: string
  location: string
  skill: string
  tag: string
  semanticQuery: string
}

const EMPTY_CONDITIONS: SearchConditions = {
  industryId: '',
  location: '',
  skill: '',
  tag: '',
  semanticQuery: '',
}

/** 条件を API の絞り込みに変換する。state には依存しない。 */
function buildFilters(c: SearchConditions, offset: number): StudentFilters {
  return {
    industryId: c.industryId ? Number(c.industryId) : undefined,
    location: c.location.trim() || undefined,
    skill: c.skill.trim() || undefined,
    tag: c.tag.trim() || undefined,
    limit: PAGE_SIZE,
    offset,
  }
}

/** この画面で送信を終えた学生を、状態の無い（未送信の）検索結果に「送信済み」として重ねる。 */
function withSent(list: StudentListItem[], sentUserIds: Set<number>): StudentListItem[] {
  return list.map((item) =>
    !item.scout_status && sentUserIds.has(item.user_id) ? { ...item, scout_status: 'sent' } : item,
  )
}

function tabFromParams(params: URLSearchParams | null): StudentsTab {
  return params?.get('tab') === 'history' ? 'history' : 'search'
}

export function StudentSearchContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const tab = tabFromParams(searchParams)

  const [items, setItems] = useState<StudentListItem[]>([])
  const [total, setTotal] = useState(0)
  const [industries, setIndustries] = useState<IndustryOption[]>([])
  const [tagNames, setTagNames] = useState<string[]>([])

  const [industryId, setIndustryId] = useState('')
  const [location, setLocation] = useState('')
  const [skill, setSkill] = useState('')
  const [tag, setTag] = useState('')
  const [semanticQuery, setSemanticQuery] = useState('')
  const [page, setPage] = useState(0)
  // 最後に成功した検索の条件。ページ送りはこれを使う（入力欄の未送信の変更は使わない）
  const [appliedConditions, setAppliedConditions] = useState<SearchConditions>(EMPTY_CONDITIONS)

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  // セマンティック検索中は関連度順のためページングを無効化する
  const [isSemantic, setIsSemantic] = useState(false)
  // 審査前の企業向けの一覧（仮名表示）。詳細・AI 検索へは進めない（SOCAIAGENT-907）
  const [restricted, setRestricted] = useState(false)
  const [scoutTarget, setScoutTarget] = useState<StudentListItem | null>(null)
  // 検索の応答が前後したとき、最後に出した検索の結果だけを反映するための連番
  const searchSeq = useRef(0)
  // この画面で送信を終えた学生。送信前に出した検索の応答が後から着いても「未送信」に戻さない
  const sentUserIds = useRef(new Set<number>())

  const setTab = (next: StudentsTab) => {
    if (next === 'history') {
      router.replace('/company-portal/students?tab=history')
      return
    }
    router.replace('/company-portal/students')
  }

  const runSearch = useCallback(async (conditions: SearchConditions, nextPage: number) => {
    const seq = ++searchSeq.current
    const isLatest = () => seq === searchSeq.current
    setLoading(true)
    setError('')
    try {
      const filters = buildFilters(conditions, nextPage * PAGE_SIZE)
      const query = conditions.semanticQuery.trim()
      const result = query
        ? await companyStudentService.semanticSearch(query, { ...filters, offset: 0 })
        : await companyStudentService.search(filters)
      if (!isLatest()) return
      setItems(withSent(result.items, sentUserIds.current))
      setTotal(result.total)
      setRestricted(Boolean(result.restricted))
      setIsSemantic(Boolean(query))
      setPage(query ? 0 : nextPage)
      // 表示中の一覧に対応する条件。失敗・古い応答のときは更新しない
      setAppliedConditions(conditions)
    } catch (e) {
      if (isLatest()) setError(e instanceof Error ? e.message : '検索に失敗しました')
    } finally {
      if (isLatest()) setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (!companyAuthService.getStoredUser()) {
      router.replace('/company-portal/sign-in')
      return
    }
    const seq = ++searchSeq.current
    const isLatest = () => seq === searchSeq.current
    Promise.all([
      companyStudentService.search({ limit: PAGE_SIZE, offset: 0 }),
      companyStudentService.listTagNames().catch(() => ({ items: [] })),
      fetch('/api/company-portal/industries', {
        headers: companyAuthService.getAuthHeaders(),
      })
        .then((r) => (r.ok ? r.json() : { items: [] }))
        .catch(() => ({ items: [] })),
    ])
      .then(([result, tags, industryRes]) => {
        setTagNames(tags.items || [])
        setIndustries((industryRes.items as IndustryOption[]) || [])
        // 初回取得より後に検索が出ていれば、一覧はその結果を優先する
        if (!isLatest()) return
        setItems(withSent(result.items, sentUserIds.current))
        setTotal(result.total)
        setRestricted(Boolean(result.restricted))
      })
      .catch((e: unknown) => {
        // サーバーの理由を捨てずに出す。理由が無いときだけ決まり文句にする
        if (isLatest()) setError(e instanceof Error && e.message ? e.message : '学生一覧の取得に失敗しました')
      })
      .finally(() => {
        if (isLatest()) setLoading(false)
      })
  }, [router])

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    void runSearch({ industryId, location, skill, tag, semanticQuery }, 0)
  }

  const clearFilters = () => {
    setIndustryId('')
    setLocation('')
    setSkill('')
    setTag('')
    setSemanticQuery('')
    // 空の条件で再検索する（意味検索は呼ばれない）
    void runSearch(EMPTY_CONDITIONS, 0)
  }

  const openScout = (e: MouseEvent, student: StudentListItem) => {
    e.preventDefault()
    e.stopPropagation()
    setScoutTarget(student)
  }

  const onScoutSent = (userId: number) => {
    sentUserIds.current.add(userId)
    setItems((prev) =>
      prev.map((item) => (item.user_id === userId ? { ...item, scout_status: 'sent' } : item)),
    )
    // 送信中に閉じて別の学生を開いていたら、そちらのダイアログは閉じない
    setScoutTarget((current) => (current?.user_id === userId ? null : current))
  }

  const renderStudentCard = (student: StudentListItem, index: number) => {
    // 審査前はスカウトを送れないので、状態は出さない（サーバーも scout_status を返さない）
    const statusLabel = restricted ? null : student.scout_status ? (
      <MarkLabel {...scoutMark(student.scout_status)} />
    ) : (
      <Typography component="span" variant="body2" color="text.secondary">
        未送信
      </Typography>
    )

    const body = (
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="flex-start" gap={1} flexWrap="wrap">
          <Typography variant="h6">{student.name || student.pseudonym || '氏名非公開'}</Typography>
          {statusLabel}
        </Stack>
        <Typography variant="body2" color="text.secondary">
          {[student.school_name, student.target_level].filter(Boolean).join(' / ')}
        </Typography>
        <Divider sx={{ my: 1 }} />
        <Stack spacing={0.5}>
          {student.desired_industry_name && (
            <Typography variant="body2">希望業界: {student.desired_industry_name}</Typography>
          )}
          {student.desired_location && (
            <Typography variant="body2">希望勤務地: {student.desired_location}</Typography>
          )}
          {student.certifications_acquired && (
            <Typography variant="body2">取得資格: {student.certifications_acquired}</Typography>
          )}
        </Stack>
        {student.tags.length > 0 && (
          <Stack direction="row" spacing={1} sx={{ mt: 1, flexWrap: 'wrap', gap: 1 }}>
            {student.tags.map((t) => (
              <Chip key={t.id} label={t.tag_name} size="small" />
            ))}
          </Stack>
        )}
      </CardContent>
    )

    return (
      <Card
        key={student.user_id || student.pseudonym || index}
        elevation={0}
        sx={{
          border: '1px solid',
          borderColor: 'divider',
          borderRadius: '4px',
        }}
      >
        {/* 審査前（restricted）は仮名だけで、詳細へは進ませない（SOCAIAGENT-907） */}
        {restricted ? (
          body
        ) : (
          <>
            <CardActionArea component={NextLink} href={`/company-portal/students/${student.user_id}`}>
              {body}
            </CardActionArea>
            <CardActions sx={{ px: 2, pb: 2, pt: 0 }}>
              <Button size="small" variant="outlined" onClick={(e) => openScout(e, student)}>
                スカウトを送る
              </Button>
            </CardActions>
          </>
        )}
      </Card>
    )
  }

  return (
    <PageContainer maxWidth={1080}>
      <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 1 }}>
        学生を探す
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        公開に同意した学生のみが表示されます。スカウトの送信と送信履歴もこの画面で確認できます。
      </Typography>

      <Tabs
        value={tab}
        onChange={(_, value: StudentsTab) => setTab(value)}
        sx={{ mb: 3, borderBottom: 1, borderColor: 'divider' }}
        aria-label="学生を探すと送信履歴"
      >
        <Tab label="学生を探す" value="search" {...tabA11yProps(TAB_ID_PREFIX, 'search')} />
        <Tab label="送信履歴" value="history" {...tabA11yProps(TAB_ID_PREFIX, 'history')} />
      </Tabs>

      <TabPanel idPrefix={TAB_ID_PREFIX} value="history" selectedValue={tab}>
        <ScoutHistoryContent />
      </TabPanel>
      <TabPanel idPrefix={TAB_ID_PREFIX} value="search" selectedValue={tab}>
        <>
          <Card
            component="form"
            onSubmit={onSubmit}
            elevation={0}
            sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px', mb: 3 }}
          >
            <CardContent>
              <TextField
                fullWidth
                label="自然文で検索"
                placeholder="例: リーダーシップ経験があってReactができる学生"
                value={semanticQuery}
                onChange={(e) => setSemanticQuery(e.target.value)}
                disabled={restricted}
                helperText={
                  restricted
                    ? '自然文での検索は、企業の審査が完了すると使えます'
                    : '入力すると意味の近い学生を関連度順で表示します（下のフィルタと併用できます）'
                }
                sx={{ mb: 2 }}
              />
              <Stack direction={{ xs: 'column', md: 'row' }} spacing={2} sx={{ mb: 2 }}>
                <TextField
                  select
                  fullWidth
                  label="希望業界"
                  value={industryId}
                  onChange={(e) => setIndustryId(e.target.value)}
                >
                  <MenuItem value="">指定なし</MenuItem>
                  {industries.map((industry) => (
                    <MenuItem key={industry.id} value={String(industry.id)}>
                      {industry.level > 0 ? `　${industry.name}` : industry.name}
                    </MenuItem>
                  ))}
                </TextField>
                <TextField
                  fullWidth
                  label="希望勤務地"
                  value={location}
                  onChange={(e) => setLocation(e.target.value)}
                />
                <TextField
                  fullWidth
                  label="スキル・資格"
                  value={skill}
                  onChange={(e) => setSkill(e.target.value)}
                />
                <TextField
                  select
                  fullWidth
                  label="自社タグ"
                  value={tag}
                  onChange={(e) => setTag(e.target.value)}
                >
                  <MenuItem value="">指定なし</MenuItem>
                  {tagNames.map((name) => (
                    <MenuItem key={name} value={name}>
                      {name}
                    </MenuItem>
                  ))}
                </TextField>
              </Stack>
              <Stack direction="row" spacing={1}>
                <Button type="submit" variant="contained" disabled={loading}>
                  検索
                </Button>
                <Button type="button" variant="text" onClick={clearFilters} disabled={loading}>
                  条件をクリア
                </Button>
              </Stack>
            </CardContent>
          </Card>

          {error && (
            <Alert severity="error" sx={{ mb: 2 }}>
              {error}
            </Alert>
          )}

          {restricted && !error && (
            <Alert severity="info" sx={{ mb: 2 }}>
              企業の審査が完了するまでは、学生を仮名で表示し、氏名・学校名などは表示しません。学生の詳細の閲覧とスカウトの送信は、審査完了後に使えます。
            </Alert>
          )}

          {loading ? (
            <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
              <CircularProgress />
            </Box>
          ) : (
            <>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                {isSemantic ? `関連度順 ${items.length} 件` : `${total} 件`}
              </Typography>

              {/* 失敗したときは「該当なし」と誤解させない。前の一覧があればそのまま残す */}
              {items.length === 0 ? (
                error ? null : <Alert severity="info">条件に一致する学生が見つかりませんでした。</Alert>
              ) : (
                <Stack spacing={2}>{items.map((student, index) => renderStudentCard(student, index))}</Stack>
              )}

              {!isSemantic && total > PAGE_SIZE && (
                <Stack direction="row" spacing={1} justifyContent="center" sx={{ mt: 3 }}>
                  <Button disabled={page === 0} onClick={() => void runSearch(appliedConditions, page - 1)}>
                    前へ
                  </Button>
                  <Button
                    disabled={(page + 1) * PAGE_SIZE >= total}
                    onClick={() => void runSearch(appliedConditions, page + 1)}
                  >
                    次へ
                  </Button>
                </Stack>
              )}
            </>
          )}
        </>
      </TabPanel>

      {scoutTarget && (
        <SendScoutDialog
          open
          userId={scoutTarget.user_id}
          studentName={scoutTarget.name || '氏名非公開'}
          onClose={() => setScoutTarget(null)}
          onSent={() => onScoutSent(scoutTarget.user_id)}
        />
      )}
    </PageContainer>
  )
}
