import { PageLoading } from '@/components/common/PageLoading'

export function GitHubSkillsLoading() {
  return (
    <PageLoading message="GitHubスキルを読み込み中" fullScreen={false} showBrand={false} />
  )
}
