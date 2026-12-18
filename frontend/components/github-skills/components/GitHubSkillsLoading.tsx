import { PageLoading } from '@/components/common/PageLoading'

export function GitHubSkillsLoading() {
  return (
    <PageLoading message="GitHub スキルを読み込み中" fullScreen={false} showBrand={false} />
  )
}
