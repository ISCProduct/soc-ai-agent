'use client'

import { Component, useState, type ReactNode } from 'react'
import dynamic from 'next/dynamic'

import Avatar2D from './Avatar2D'

// Live2D / Three は WebGL(window)前提のため ssr:false。
const Live2DAvatar = dynamic(() => import('./Live2DAvatar'), { ssr: false })
const ThreeAvatar = dynamic(() => import('./ThreeAvatar'), { ssr: false })

export type AvatarRenderer = 'three' | 'live2d' | '2d'

/**
 * ビルド時の表示方式。既定は 2d。
 * NEXT_PUBLIC_LIVE2D_ENABLED=true は移行期間のあいだ live2d と同じ扱い（SOCAIAGENT-749）。
 */
export function preferredAvatarRenderer(): AvatarRenderer {
  const v = process.env.NEXT_PUBLIC_AVATAR_RENDERER
  if (v === 'three' || v === 'live2d' || v === '2d') return v
  if (process.env.NEXT_PUBLIC_LIVE2D_ENABLED === 'true') return 'live2d'
  return '2d'
}

export interface InterviewerAvatarProps {
  gender: 'male' | 'female'
  level: number
  speaking: boolean
  active: boolean
  pending?: boolean
  acknowledgeSignal?: number
  /** 学生が録音中（聞いている姿勢用） */
  listening?: boolean
}

/**
 * 読み込み・描画例外を受け止め、次の代替へ切り替える境界。
 */
class AvatarBoundary extends Component<
  { label: string; onError: () => void; children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidCatch(error: unknown) {
    console.error(`[InterviewerAvatar] ${this.props.label} の描画に失敗したため代替表示へ切り替えます`, error)
    this.props.onError()
  }

  render() {
    return this.state.failed ? null : this.props.children
  }
}

/**
 * 面接官アバターの描画エンジンを選ぶ入口。
 *
 * `NEXT_PUBLIC_AVATAR_RENDERER=three|live2d|2d` で優先方式を選び、
 * 失敗時は three → live2d → 2d の順に落とす（既定は 2d 直出し）。
 */
export default function InterviewerAvatar(props: InterviewerAvatarProps) {
  const preferred = preferredAvatarRenderer()
  const [renderer, setRenderer] = useState<AvatarRenderer>(preferred)
  const { listening, ...base } = props

  if (renderer === '2d') {
    return <Avatar2D {...base} />
  }

  if (renderer === 'three') {
    const fallback = () => setRenderer('live2d')
    // three 失敗時は NEXT_PUBLIC_LIVE2D_ENABLED に関係なく Live2D を試す。
    // 資産が無い環境では 404 を 1 回受けてから 2D に落ちる（staging / 本番は両方配っている）。
    // key を分ける。同じ AvatarBoundary を使い回すと failed が残って代替が空になる。
    return (
      <AvatarBoundary key="three" label="3D" onError={fallback}>
        <ThreeAvatar {...base} listening={listening} onUnavailable={fallback} />
      </AvatarBoundary>
    )
  }

  // live2d
  const fallback = () => setRenderer('2d')
  return (
    <AvatarBoundary key="live2d" label="Live2D" onError={fallback}>
      <Live2DAvatar {...base} onUnavailable={fallback} />
    </AvatarBoundary>
  )
}
