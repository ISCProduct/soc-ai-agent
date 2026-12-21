import { ServiceErrorView } from '@/components/common/ServiceErrorView'

// 存在しないURL。共通レイアウトのサイドバーの横が空白にならないよう、本文に案内を出す。
export default function NotFound() {
  return <ServiceErrorView kind="notFound" />
}
