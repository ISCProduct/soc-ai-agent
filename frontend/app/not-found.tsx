'use client'

import { useEffect } from 'react'
import { setInterviewSessionActive } from '@/app/interview/sessionChrome'
import { ServiceErrorView } from '@/components/common/ServiceErrorView'

// 存在しないURL。共通レイアウトはパスで出し分けるため、未知のパスでもサイドバー等が出てしまう。
// 面接の全画面表示と同じ共有フラグで、この画面の間だけサイドバー・上部ナビ・通知ベル・下部ナビを隠す。
export default function NotFound() {
  useEffect(() => {
    setInterviewSessionActive(true)
    return () => setInterviewSessionActive(false)
  }, [])
  return <ServiceErrorView kind="notFound" />
}
