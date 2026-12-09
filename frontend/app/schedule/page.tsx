import PageContent from './page-content'
import { NotificationBell } from '@/components/layout/NotificationBell'
import { requireSessionUser } from '@/lib/auth/server'

export default async function Page() {
  await requireSessionUser()
  return <PageContent notificationBell={<NotificationBell placement="inline" />} />
}
