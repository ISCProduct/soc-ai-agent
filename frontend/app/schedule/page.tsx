import PageContent from './page-content'
import { GlobalNavMenu } from '@/components/layout/GlobalNavMenu'
import { NotificationBell } from '@/components/layout/NotificationBell'
import { requireSessionUser } from '@/lib/auth/server'

export default async function Page() {
  await requireSessionUser()
  return (
    <PageContent headerActions={<>
      <GlobalNavMenu placement="inline" />
      <NotificationBell placement="inline" />
    </>} />
  )
}
