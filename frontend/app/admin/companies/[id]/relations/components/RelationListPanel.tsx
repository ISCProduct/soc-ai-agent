'use client'

import { useMemo } from 'react'
import { Box, Button, Chip, Divider, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { AdminPanel } from '@/components/admin/AdminPanel'
import { groupRelationsByCategory, RELATION_CATEGORY_LABELS } from '@/lib/relation-graph'
import { RELATION_LABELS, type RelationEntry } from '../types'

/** 「関連企業の一覧」。分類ごと・社名ごとにまとめて、1件ずつ編集・削除できる */
export function RelationListPanel({
  relations,
  busy,
  onAdd,
  onUpdate,
  onRemove,
}: {
  relations: RelationEntry[]
  busy: boolean
  onAdd: () => void
  onUpdate: (index: number, patch: Partial<RelationEntry>) => void
  onRemove: (index: number) => void
}) {
  const groupedRelations = useMemo(() => groupRelationsByCategory(relations), [relations])
  return (
    <AdminPanel
      title="関連企業の一覧"
      headerRight={
        <Button size="small" variant="outlined" onClick={onAdd} disabled={busy}>
          行を追加
        </Button>
      }
    >
      <Box sx={{ px: 2.5, py: 2 }}>
        {relations.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            まだ関連企業がありません。「情報を取得して確認」か「行を追加」で登録できます。
          </Typography>
        ) : (
          <Stack spacing={2}>
            {groupedRelations.map((categoryGroup) => (
              <Box key={categoryGroup.category}>
                <Typography variant="subtitle2" color="text.secondary" sx={{ mb: 1 }}>
                  {RELATION_CATEGORY_LABELS[categoryGroup.category]}
                </Typography>
                <Stack spacing={1.5}>
                  {categoryGroup.companies.map((companyGroup) => (
                    <Box
                      key={companyGroup.name}
                      sx={{ p: 2, border: '1px solid', borderColor: 'divider', borderRadius: 1 }}
                    >
                      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1.5 }}>
                        <Typography variant="body1" fontWeight={700}>
                          {companyGroup.name}
                        </Typography>
                        <Chip size="small" label={`${companyGroup.entries.length}件`} />
                      </Stack>
                      <Stack spacing={1.5} divider={<Divider flexItem />}>
                        {companyGroup.entries.map(({ index, relation: rel }) => (
                          <Stack key={index} spacing={1.5}>
                            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                              <TextField
                                label="関連企業名"
                                value={rel.name}
                                onChange={(e) => onUpdate(index, { name: e.target.value })}
                                sx={{ flex: 2 }}
                                size="small"
                              />
                              <TextField
                                select
                                label="関係の種類"
                                value={rel.relation_type}
                                onChange={(e) => onUpdate(index, { relation_type: e.target.value })}
                                sx={{ flex: 1, minWidth: 140 }}
                                size="small"
                              >
                                <MenuItem value="capital_subsidiary">子会社</MenuItem>
                                <MenuItem value="capital_affiliate">関連会社</MenuItem>
                                <MenuItem value="business_partner">取引先</MenuItem>
                                <MenuItem value="business_procurement">調達（gBiz）</MenuItem>
                                <MenuItem value="business_subsidy">補助金（gBiz）</MenuItem>
                              </TextField>
                            </Stack>
                            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'flex-start' }}>
                              <TextField
                                label="取引内容・関係の内容"
                                value={rel.description || ''}
                                onChange={(e) => onUpdate(index, { description: e.target.value })}
                                placeholder={
                                  rel.relation_type === 'business_partner'
                                    ? '例: 決済代行（空なら表示は「主要取引先」）'
                                    : '例: 完全子会社'
                                }
                                helperText={
                                  rel.relation_type === 'business_partner'
                                    ? rel.description?.trim()
                                      ? '具体的な取引内容（推定でも可）'
                                      : '未入力のため一覧・図では「主要取引先」と表示されます'
                                    : '出資比率・提携内容など、分かる範囲で具体的に'
                                }
                                sx={{ flex: 1 }}
                                size="small"
                                multiline
                                minRows={2}
                              />
                              <Chip
                                size="small"
                                label={
                                  rel.relation_type === 'business_partner' && !rel.description?.trim()
                                    ? '主要取引先'
                                    : RELATION_LABELS[rel.relation_type] || rel.relation_type
                                }
                                sx={{ mt: { sm: 1 } }}
                              />
                              <Button size="small" color="error" onClick={() => onRemove(index)} sx={{ mt: { sm: 1 } }}>
                                削除
                              </Button>
                            </Stack>
                          </Stack>
                        ))}
                      </Stack>
                    </Box>
                  ))}
                </Stack>
              </Box>
            ))}
          </Stack>
        )}
      </Box>
    </AdminPanel>
  )
}
