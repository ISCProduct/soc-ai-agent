'use client'

import { useEffect, useRef } from 'react'
import { Box } from '@mui/material'
import * as THREE from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js'
import { getAiAudioMeter } from '@/lib/interview/ai-audio-meter'
import {
  mouthOpenValue,
  normalizeLevel,
  nodAngleY,
  smoothMouth,
  valueAt,
} from '@/lib/interview/live2d-params'
import { SHAPE_TO_MORPH, type MouthShape } from '@/lib/interview/mouth-cues'
import { pulse } from '@/lib/interview/live2d-motion'
import type { InterviewerAvatarProps } from './InterviewerAvatar'

const MODEL_URL: Record<'male' | 'female', string> = {
  male: '/avatar3d/interviewers/male.glb',
  female: '/avatar3d/interviewers/female.glb',
}

const BLINK_INTERVAL_SEC: [number, number] = [2.0, 5.0]
const BLINK_DURATION_SEC = 0.15
const NOD_DURATION_SEC = 0.4
const NOD_DEPTH_DEG = 5
const GAZE_INTERVAL_SEC: [number, number] = [3.0, 6.0]
const HEAD_SWAY_AMP_DEG = 1.5
const MAX_RENDER_DIMENSION = 420

function between([lo, hi]: [number, number], rand: () => number): number {
  return lo + rand() * (hi - lo)
}

function disposeSceneResources(root: THREE.Object3D) {
  root.traverse((obj) => {
    const mesh = obj as THREE.Mesh
    mesh.geometry?.dispose()
    const materials = mesh.material
    const list = Array.isArray(materials) ? materials : materials ? [materials] : []
    for (const mat of list) {
      for (const value of Object.values(mat)) {
        if (value instanceof THREE.Texture) value.dispose()
      }
      mat.dispose()
    }
  })
}

function lipSyncOffsetSec(): number {
  try {
    const v = Number(localStorage.getItem('lipSyncOffsetMs'))
    return Number.isFinite(v) ? v / 1000 : 0
  } catch {
    return 0
  }
}

function cappedRenderSize(width: number, height: number, pixelRatio: number): { width: number; height: number } {
  const maxLogical = MAX_RENDER_DIMENSION / pixelRatio
  const scale = Math.min(1, maxLogical / Math.max(width, height, 1))
  return { width: Math.round(width * scale), height: Math.round(height * scale) }
}

type MorphMesh = { mesh: THREE.Mesh; index: number }

function findMorph(root: THREE.Object3D, name: string): MorphMesh[] {
  const out: MorphMesh[] = []
  root.traverse((obj) => {
    if (!(obj instanceof THREE.Mesh) || !obj.morphTargetDictionary || !obj.morphTargetInfluences) return
    const idx = obj.morphTargetDictionary[name]
    if (idx !== undefined) out.push({ mesh: obj, index: idx })
  })
  return out
}

function findBone(root: THREE.Object3D, name: string): THREE.Object3D | null {
  let found: THREE.Object3D | null = null
  root.traverse((obj) => {
    if (!found && obj.name === name) found = obj
  })
  return found
}

type ThreeAvatarProps = InterviewerAvatarProps & {
  listening?: boolean
  onUnavailable?: () => void
}

/**
 * Blender 製 .glb の3D面接官。表情 aa/ih/… と骨 Head/Neck/… をコードで動かす（SOCAIAGENT-749）。
 */
export default function ThreeAvatar({
  gender,
  speaking,
  active,
  pending = false,
  acknowledgeSignal = 0,
  listening = false,
  onUnavailable,
}: ThreeAvatarProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const speakingRef = useRef(speaking)
  const pendingRef = useRef(pending)
  const listeningRef = useRef(listening)
  const activeRef = useRef(active)
  const ackRef = useRef(acknowledgeSignal)
  const onUnavailableRef = useRef(onUnavailable)
  onUnavailableRef.current = onUnavailable

  useEffect(() => { speakingRef.current = speaking }, [speaking])
  useEffect(() => { pendingRef.current = pending }, [pending])
  useEffect(() => { listeningRef.current = listening }, [listening])
  useEffect(() => { activeRef.current = active }, [active])
  useEffect(() => { ackRef.current = acknowledgeSignal }, [acknowledgeSignal])

  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    let disposed = false
    let rafId = 0
    const rand = Math.random
    const scene = new THREE.Scene()
    const camera = new THREE.PerspectiveCamera(35, 1, 0.1, 20)
    camera.position.set(0, 0.15, 1.35)
    const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true })
    const pixelRatio = Math.min(window.devicePixelRatio || 1, 2)
    renderer.setPixelRatio(pixelRatio)
    renderer.outputColorSpace = THREE.SRGBColorSpace
    container.appendChild(renderer.domElement)

    scene.add(new THREE.AmbientLight(0xffffff, 1.1))
    const key = new THREE.DirectionalLight(0xffffff, 1.3)
    key.position.set(1.5, 2, 2)
    scene.add(key)

    const morphs: Record<string, MorphMesh[]> = {}
    let head: THREE.Object3D | null = null
    let neck: THREE.Object3D | null = null
    let leftEye: THREE.Object3D | null = null
    let rightEye: THREE.Object3D | null = null
    let headRestX = 0
    let neckRestY = 0
    let mouthSmoothed = 0
    let peak = 0.15
    let blinkNext = 0
    let blinkStarted: number | null = null
    let nodStarted: number | null = null
    let lastAck = ackRef.current
    let gazeNext = 0
    let gazeUntil = 0
    let gazeYaw = 0
    let lastT = performance.now() / 1000
    const levelHistory: Array<{ t: number; v: number }> = []

    const resize = () => {
      const w = container.clientWidth || 1
      const h = container.clientHeight || 1
      camera.aspect = w / h
      camera.updateProjectionMatrix()
      const size = cappedRenderSize(w, h, pixelRatio)
      renderer.setSize(size.width, size.height, false)
      renderer.domElement.style.width = '100%'
      renderer.domElement.style.height = '100%'
    }
    resize()
    const ro = new ResizeObserver(resize)
    ro.observe(container)

    const fail = (reason: unknown) => {
      console.error('[ThreeAvatar] 3D の読み込み/描画に失敗したため代替表示へ切り替えます', reason)
      onUnavailableRef.current?.()
    }

    const loader = new GLTFLoader()
    loader.load(
      MODEL_URL[gender],
      (gltf) => {
        if (disposed) return
        const root = gltf.scene
        // 必須表情の有無を確認。欠けていれば Live2D/2D へ。
        for (const name of ['aa', 'ih', 'ou', 'ee', 'oh', 'blinkLeft', 'blinkRight']) {
          morphs[name] = findMorph(root, name)
          if (morphs[name].length === 0) {
            fail(`表情 ${name} がありません`)
            return
          }
        }
        const chest = findBone(root, 'Chest')
        head = findBone(root, 'Head')
        neck = findBone(root, 'Neck')
        leftEye = findBone(root, 'LeftEye')
        rightEye = findBone(root, 'RightEye')
        // REQUIRED_BONES と揃える（Chest 欠落を usable 扱いにしない）
        if (!chest || !head || !neck || !leftEye || !rightEye) {
          fail('必須の骨（Chest/Neck/Head/LeftEye/RightEye）が揃っていません')
          return
        }
        headRestX = head.rotation.x
        neckRestY = neck.rotation.y

        // 胸から上がカメラに収まるようスケール・位置を調整
        const box = new THREE.Box3().setFromObject(root)
        const size = box.getSize(new THREE.Vector3())
        const center = box.getCenter(new THREE.Vector3())
        const scale = 0.9 / Math.max(size.y, 0.01)
        root.scale.setScalar(scale)
        root.position.sub(center.multiplyScalar(scale))
        root.position.y -= size.y * scale * 0.15
        scene.add(root)

        const tick = () => {
          if (disposed) return
          rafId = requestAnimationFrame(tick)
          const now = performance.now() / 1000
          const dt = Math.min(0.05, Math.max(0, now - lastT))
          lastT = now

          const meter = getAiAudioMeter()
          const raw = meter?.read() ?? 0
          levelHistory.push({ t: now, v: raw })
          while (levelHistory.length > 120) levelHistory.shift()
          const delayed = valueAt(levelHistory, now - (meter?.latencySec ?? 0) - lipSyncOffsetSec())
          const norm = normalizeLevel(delayed, peak, dt)
          peak = norm.peak
          const openTarget = mouthOpenValue(norm.level, speakingRef.current)
          mouthSmoothed = smoothMouth(mouthSmoothed, openTarget, dt)

          // 口の形
          for (const name of ['aa', 'ih', 'ou', 'ee', 'oh']) {
            for (const m of morphs[name] ?? []) {
              if (m.mesh.morphTargetInfluences) m.mesh.morphTargetInfluences[m.index] = 0
            }
          }
          let shape: MouthShape | null = null
          let shapeWeight = 1
          if (meter && speakingRef.current) {
            const t = Math.max(0, meter.currentTime() - (meter.latencySec || 0) - lipSyncOffsetSec())
            const frame = meter.cueAt(t)
            shape = frame.shape
            shapeWeight = frame.weight
          }
          const morphName = shape ? SHAPE_TO_MORPH[shape] : 'aa'
          if (morphName && mouthSmoothed > 0.01) {
            for (const m of morphs[morphName] ?? []) {
              if (m.mesh.morphTargetInfluences) {
                m.mesh.morphTargetInfluences[m.index] = mouthSmoothed * shapeWeight
              }
            }
          }

          // まばたき
          if (blinkNext === 0) blinkNext = now + between(BLINK_INTERVAL_SEC, rand)
          if (blinkStarted === null && now >= blinkNext) blinkStarted = now
          let blink = 0
          if (blinkStarted !== null) {
            const p = (now - blinkStarted) / BLINK_DURATION_SEC
            if (p >= 1) {
              blinkStarted = null
              blinkNext = now + between(BLINK_INTERVAL_SEC, rand)
            } else {
              blink = pulse(p)
            }
          }
          for (const name of ['blinkLeft', 'blinkRight']) {
            for (const m of morphs[name] ?? []) {
              if (m.mesh.morphTargetInfluences) m.mesh.morphTargetInfluences[m.index] = blink
            }
          }

          // うなずき
          if (ackRef.current !== lastAck) {
            lastAck = ackRef.current
            if (activeRef.current && lastAck > 0) nodStarted = now
          }
          let nod = 0
          if (nodStarted !== null) {
            const p = (now - nodStarted) / NOD_DURATION_SEC
            if (p >= 1) nodStarted = null
            else nod = nodAngleY(p) / 12 // live2d は 12° 基準。3D は 5°。
          }

          // 視線・頭の揺れ・姿勢
          if (gazeNext === 0) gazeNext = now + between(GAZE_INTERVAL_SEC, rand)
          if (now >= gazeNext) {
            gazeYaw = (rand() * 2 - 1) * (3 * Math.PI / 180)
            gazeUntil = now + 0.5
            gazeNext = now + between(GAZE_INTERVAL_SEC, rand)
          }
          const gazing = now < gazeUntil
          const thinking = pendingRef.current && !speakingRef.current
          const listen = listeningRef.current
          const swayAmp = listen ? HEAD_SWAY_AMP_DEG * 0.5 : HEAD_SWAY_AMP_DEG
          const sway = Math.sin(now * ((2 * Math.PI) / (4 + rand() * 0.01))) * (swayAmp * Math.PI / 180)

          if (head) {
            head.rotation.x = headRestX + nod * (NOD_DEPTH_DEG * Math.PI / 180) + (thinking ? 0.04 : 0)
          }
          if (neck) {
            neck.rotation.y = neckRestY + (listen ? 0 : sway)
          }
          const eyeYaw = listen ? 0 : (gazing ? gazeYaw : 0)
          const eyePitch = thinking ? 0.05 : 0
          if (leftEye) {
            leftEye.rotation.y = eyeYaw
            leftEye.rotation.x = eyePitch
          }
          if (rightEye) {
            rightEye.rotation.y = eyeYaw
            rightEye.rotation.x = eyePitch
          }

          renderer.render(scene, camera)
        }
        rafId = requestAnimationFrame(tick)
      },
      undefined,
      (err) => fail(err),
    )

    return () => {
      disposed = true
      cancelAnimationFrame(rafId)
      ro.disconnect()
      disposeSceneResources(scene)
      renderer.dispose()
      if (renderer.domElement.parentElement === container) container.removeChild(renderer.domElement)
    }
  }, [gender])

  return (
    <Box
      ref={containerRef}
      sx={{ width: '100%', height: '100%', minHeight: 120 }}
      aria-hidden
    />
  )
}
