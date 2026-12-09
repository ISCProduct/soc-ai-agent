'use client'

import { useEffect, useState } from 'react'
import {
  Box,
  Card,
  CardContent,
  CircularProgress,
  FormControlLabel,
  FormGroup,
  Switch,
  Typography,
} from '@mui/material'
import NotificationsIcon from '@mui/icons-material/Notifications'
import { Alert } from '@/components/common/Alert'
import { authService } from '@/lib/auth'

const ENDPOINT = '/api/notification-settings'

export type NotificationSettings = {
  schedule_day_before: boolean
  schedule_same_day: boolean
  schedule_email: boolean
}

type Key = keyof NotificationSettings

const ITEMS: { key: Key; label: string; help: string }[] = [
  { key: 'schedule_day_before', label: '前日に知らせる', help: '予定の前日に「明日の予定」を通知します。' },
  { key: 'schedule_same_day', label: '当日の朝に知らせる', help: '予定の当日の朝（7時台）に「今日の予定」を通知します。' },
  {
    key: 'schedule_email',
    label: 'メールでも受け取る',
    help: '上の通知をメールでも送ります。メールアドレスの認証が済んでいるときだけ届きます。',
  },
]

const SAVED_MESSAGE: Record<Key, [on: string, off: string]> = {
  schedule_day_before: ['前日の通知をオンにしました', '前日の通知をオフにしました'],
  schedule_same_day: ['当日の朝の通知をオンにしました', '当日の朝の通知をオフにしました'],
  schedule_email: ['メールでの通知をオンにしました', 'メールでの通知をオフにしました'],
}

function normalize(data: Partial<NotificationSettings>): NotificationSettings {
  return {
    schedule_day_before: data.schedule_day_before === true,
    schedule_same_day: data.schedule_same_day === true,
    schedule_email: data.schedule_email === true,
  }
}

async function fetchSettings(): Promise<NotificationSettings> {
  const r = await fetch(ENDPOINT, { headers: authService.getUserFetchHeaders() })
  if (!r.ok) throw new Error('failed')
  return normalize(await r.json())
}

/**
 * 予定（締切・面接など）の通知の設定（SOCAIAGENT-603）。
 *
 * スイッチを切り替えた時点で、3つまとめて保存する（バックエンドは3つとも必須）。
 * 保存の応答が失敗したら、今の値を取り直して表示する（応答だけ失われて実際は保存されている場合に、
 * 保存前の値を決め打ちで見せない）。取り直せなければスイッチを出さない。
 */
export function NotificationSettingsCard() {
  const [settings, setSettings] = useState<NotificationSettings | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadFailed, setLoadFailed] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [savedMessage, setSavedMessage] = useState('')

  useEffect(() => {
    fetchSettings()
      .then(setSettings)
      .catch(() => setLoadFailed(true))
      .finally(() => setLoading(false))
  }, [])

  const change = async (key: Key, next: boolean) => {
    if (!settings) return
    const previous = settings
    const body = { ...settings, [key]: next }
    setSettings(body)
    setSaving(true)
    setError('')
    setSavedMessage('')
    try {
      const res = await fetch(ENDPOINT, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', ...authService.getUserFetchHeaders() },
        body: JSON.stringify(body),
      })
      if (!res.ok) throw new Error('failed')
      const saved = normalize(await res.json())
      setSettings(saved)
      setSavedMessage(SAVED_MESSAGE[key][saved[key] ? 0 : 1])
    } catch {
      setError('保存できたか確認できませんでした。表示している状態が今の設定です。')
      try {
        setSettings(await fetchSettings())
      } catch {
        setSettings(previous)
        setLoadFailed(true)
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card sx={{ borderRadius: 2 }}>
      <CardContent sx={{ p: 3 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
          <NotificationsIcon color="primary" />
          <Typography variant="h6" component="h2" fontWeight="bold">
            予定の通知
          </Typography>
        </Box>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          スケジュールに登録した締切・面接などを、アプリ内の通知（右上のベル）で知らせます。
        </Typography>

        {loading ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 1 }}>
            <CircularProgress size={24} aria-label="読み込み中" />
          </Box>
        ) : loadFailed || !settings ? (
          <Alert role="alert" severity="error">
            設定の取得に失敗しました。ページを再読み込みしてください。
          </Alert>
        ) : (
          <>
            {error && (
              <Alert role="alert" severity="error" sx={{ mb: 1 }}>
                {error}
              </Alert>
            )}
            {savedMessage && (
              <Alert role="alert" severity="success" sx={{ mb: 1 }}>
                {savedMessage}
              </Alert>
            )}
            <FormGroup>
              {ITEMS.map(({ key, label, help }) => (
                <Box key={key} sx={{ mb: 1 }}>
                  <FormControlLabel
                    control={
                      <Switch
                        checked={settings[key]}
                        disabled={saving}
                        onChange={(e) => void change(key, e.target.checked)}
                        slotProps={{ input: { 'aria-describedby': `notification-setting-${key}-help` } }}
                      />
                    }
                    label={label}
                  />
                  <Typography
                    id={`notification-setting-${key}-help`}
                    variant="caption"
                    color="text.secondary"
                    component="p"
                    sx={{ ml: 6, mt: -0.5 }}
                  >
                    {help}
                  </Typography>
                </Box>
              ))}
            </FormGroup>
          </>
        )}
      </CardContent>
    </Card>
  )
}
