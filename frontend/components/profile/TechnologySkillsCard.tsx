'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { FormEvent, useCallback, useEffect, useState } from 'react'
import {
  Autocomplete,
  Box,
  Button,
  Card,
  CardContent,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  IconButton,
  Radio,
  RadioGroup,
  Skeleton,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import { Alert } from '@/components/common/Alert'
import {
  TECHNOLOGY_CATEGORY_LABELS,
  TECHNOLOGY_LEVELS,
  Technology,
  TechnologyCategory,
  TechnologyLevel,
  fetchMyTechnologies,
  saveMyTechnologies,
  searchTechnologies,
} from '@/lib/technologies'

type Row = {
  technology_id: number
  name: string
  category: TechnologyCategory
  /** 追加した直後は未選択。自己評価を既定値で埋めない（過大・過小の偏りを作らない）。 */
  level: TechnologyLevel | null
}

const SEARCH_DEBOUNCE_MS = 250

const cardSx = { border: '1px solid', borderColor: 'divider', borderRadius: '10px' } as const

/**
 * 技術の3段階自己評価の登録（SOCAIAGENT-920）。
 * 技術は自由入力にせず、マスターから選ぶ（表記ゆれを防ぐ）。マッチングのスコアには反映しない。
 */
export function TechnologySkillsCard() {
  const [rows, setRows] = useState<Row[]>([])
  const [loadState, setLoadState] = useState<'loading' | 'error' | 'ready'>('loading')
  const [input, setInput] = useState('')
  const [options, setOptions] = useState<Technology[]>([])
  const [searching, setSearching] = useState(false)
  const [searchFailed, setSearchFailed] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const [showMissing, setShowMissing] = useState(false)

  const load = useCallback(() => {
    setLoadState('loading')
    fetchMyTechnologies()
      .then((items) => {
        setRows(items)
        setLoadState('ready')
      })
      .catch(() => setLoadState('error'))
  }, [])

  useEffect(load, [load])

  useEffect(() => {
    if (loadState !== 'ready') return
    const controller = new AbortController()
    const timer = setTimeout(() => {
      setSearching(true)
      searchTechnologies(input.trim(), controller.signal)
        .then((items) => {
          setOptions(items)
          setSearchFailed(false)
        })
        .catch(() => {
          if (controller.signal.aborted) return
          // 前の検索の候補を残すと、入力と関係ない候補が並び、失敗の文言も出ない
          setOptions([])
          setSearchFailed(true)
        })
        .finally(() => {
          if (!controller.signal.aborted) setSearching(false)
        })
    }, SEARCH_DEBOUNCE_MS)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [input, loadState])

  const change = (next: Row[]) => {
    setRows(next)
    setSaved(false)
  }

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setSaved(false)
    if (rows.some((r) => r.level === null)) {
      setShowMissing(true)
      setError('レベルを選んでいない技術があります。それぞれのレベルを選んでから保存してください。')
      return
    }
    setSaving(true)
    try {
      const items = rows.flatMap((r) => (r.level === null ? [] : [{ technology_id: r.technology_id, level: r.level }]))
      setRows(await saveMyTechnologies(items))
      setShowMissing(false)
      setSaved(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存できませんでした')
    } finally {
      setSaving(false)
    }
  }

  if (loadState === 'loading') {
    return (
      <Card elevation={0} sx={cardSx} aria-busy="true" aria-label="技術を読み込み中">
        <CardContent>
          <Skeleton width="30%" height={32} />
          <Skeleton height={56} />
          <Skeleton height={56} />
        </CardContent>
      </Card>
    )
  }

  if (loadState === 'error') {
    return (
      <Card elevation={0} sx={cardSx}>
        <CardContent>
          <Typography variant="h6" component="h2" gutterBottom>
            技術と自己評価
          </Typography>
          <ErrorState title="登録した技術を取得できませんでした。" onRetry={load} description="通信状態を確認して、もう一度お試しください。" />
        </CardContent>
      </Card>
    )
  }

  const selectable = options.filter((o) => !rows.some((r) => r.technology_id === o.id))

  return (
    <Card component="form" onSubmit={save} elevation={0} sx={cardSx}>
      <CardContent>
        <Typography variant="h6" component="h2" gutterBottom>
          技術と自己評価
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
          授業や作品づくりで使った技術と、どこまでできるかを3段階で登録します。登録した内容は「自己評価」として扱い、
          診断のスコアやおすすめ企業の順位には影響しません。企業への公開に同意している場合、氏名を出さずに企業の学生検索で使われることがあります。
        </Typography>

        <Box component="section" aria-labelledby="technology-level-guide" sx={{ mb: 2 }}>
          <Typography id="technology-level-guide" variant="subtitle2" component="h3">
            レベルの目安
          </Typography>
          <Box component="ul" sx={{ m: 0, pl: 2.5, color: 'text.secondary', typography: 'body2' }}>
            {TECHNOLOGY_LEVELS.map((l) => (
              <li key={l.level}>
                レベル{l.level}「{l.label}」: {l.description}
              </li>
            ))}
          </Box>
        </Box>

        {error && (
          <ErrorAlert error={error} sx={{ mb: 2 }} onClose={() => setError('')} />
        )}
        {saved && (
          <Alert role="alert" severity="success" sx={{ mb: 2 }}>
            技術を保存しました
          </Alert>
        )}

        <Autocomplete<Technology>
          // 保存中に変えた内容は、保存の応答で上書きされて消えるので、保存中は操作させない
          disabled={saving}
          options={selectable}
          value={null}
          inputValue={input}
          onInputChange={(_, value, reason) => {
            if (reason !== 'reset') setInput(value)
          }}
          onChange={(_, value) => {
            if (!value) return
            change([...rows, { technology_id: value.id, name: value.name, category: value.category, level: null }])
            setInput('')
          }}
          getOptionLabel={(o) => o.name}
          isOptionEqualToValue={(a, b) => a.id === b.id}
          // 絞り込みはサーバーが別名も含めて行う。画面側で名前だけで絞り直すと、別名で見つけた候補が消える。
          filterOptions={(x) => x}
          loading={searching}
          loadingText="候補を探しています..."
          noOptionsText={searchFailed ? '候補を取得できませんでした。もう一度入力してください。' : '該当する技術が見つかりません'}
          renderOption={(props, option) => {
            const { key, ...rest } = props
            return (
              <li key={key} {...rest}>
                <Box>
                  <Typography variant="body2">{option.name}</Typography>
                  <Typography variant="caption" color="text.secondary">
                    {TECHNOLOGY_CATEGORY_LABELS[option.category]}
                  </Typography>
                </Box>
              </li>
            )
          }}
          renderInput={(params) => (
            <TextField {...params} label="技術を追加" placeholder="例: Java、Python、MySQL" helperText="一覧から選んでください。一覧に無い技術は登録できません。" />
          )}
          sx={{ mb: 2 }}
        />

        {rows.length === 0 ? (
          <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
            まだ技術を登録していません。授業や作品づくりで使った技術を、上の欄から追加しましょう。
          </Typography>
        ) : (
          <Stack spacing={2} sx={{ mb: 2 }}>
            {rows.map((row) => {
              const missing = showMissing && row.level === null
              return (
                <Box key={row.technology_id} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1, borderTop: '1px solid', borderColor: 'divider', pt: 1.5 }}>
                  <FormControl component="fieldset" error={missing} sx={{ flex: 1, minWidth: 0 }}>
                    <FormLabel component="legend" sx={{ color: 'text.primary', fontWeight: 'bold' }}>
                      {row.name}
                      <Typography component="span" variant="caption" color="text.secondary" sx={{ ml: 1 }}>
                        {TECHNOLOGY_CATEGORY_LABELS[row.category]}
                      </Typography>
                    </FormLabel>
                    <RadioGroup
                      row
                      aria-disabled={saving}
                      aria-label={`${row.name}のレベル`}
                      value={row.level === null ? '' : String(row.level)}
                      onChange={(e) => {
                        const level = Number(e.target.value) as TechnologyLevel
                        change(rows.map((r) => (r.technology_id === row.technology_id ? { ...r, level } : r)))
                      }}
                    >
                      {TECHNOLOGY_LEVELS.map((l) => (
                        <FormControlLabel key={l.level} value={String(l.level)} control={<Radio disabled={saving} />} label={`${l.level}: ${l.label}`} />
                      ))}
                    </RadioGroup>
                    {missing && <FormHelperText>レベルを選んでください</FormHelperText>}
                  </FormControl>
                  <IconButton
                    disabled={saving}
                    aria-label={`${row.name}を一覧から外す`}
                    onClick={() => change(rows.filter((r) => r.technology_id !== row.technology_id))}
                  >
                    <CloseIcon />
                  </IconButton>
                </Box>
              )
            })}
          </Stack>
        )}

        <Button type="submit" variant="contained" disabled={saving}>
          {saving ? '保存中...' : '技術を保存'}
        </Button>
      </CardContent>
    </Card>
  )
}
