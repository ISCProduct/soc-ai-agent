import PageContent from './page-content'
import { requireSessionUser } from '@/lib/auth/server'

// 面接の日時を選ぶ（SOCAIAGENT-923）。リンクは応募した学生本人のセッションでしか使えない。
export default async function Page({ params }: { params: Promise<{ token: string }> }) {
  await requireSessionUser()
  const { token } = await params
  return <PageContent token={token} />
}
