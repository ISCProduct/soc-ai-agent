/**
 * 3D面接官モデルの必須ボーン・表情名（SOCAIAGENT-749 制作仕様）。
 * 名前は大文字小文字まで完全一致。
 */

export const REQUIRED_BONES = ['Chest', 'Neck', 'Head', 'LeftEye', 'RightEye'] as const

export const REQUIRED_MORPHS = [
  'aa',
  'ih',
  'ou',
  'ee',
  'oh',
  'blinkLeft',
  'blinkRight',
] as const

export const MOUTH_MORPHS = ['aa', 'ih', 'ou', 'ee', 'oh'] as const

export const MAX_AVATAR3D_BYTES = 5 * 1024 * 1024
export const MAX_TRIANGLES = 30_000
export const MAX_TEXTURE_PX = 2048

export type Avatar3dInspect = {
  bones: string[]
  morphs: string[]
  hasSkin: boolean
  triangleCount: number
  maxTexturePx: number
  hasCompression: boolean
  missingBones: string[]
  missingMorphs: string[]
}

/** glTF JSON から必須項目の過不足を調べる */
export function inspectAvatar3dGltf(gltf: {
  nodes?: Array<{ name?: string; children?: number[]; mesh?: number }>
  meshes?: Array<{
    extras?: { targetNames?: string[] }
    primitives?: Array<{
      extras?: { targetNames?: string[] }
      targets?: unknown[]
      attributes?: Record<string, number>
    }>
  }>
  skins?: unknown[]
  accessors?: Array<{ count?: number; type?: string }>
  images?: Array<{ uri?: string }>
  textures?: unknown[]
  extensionsUsed?: string[]
  extensionsRequired?: string[]
}): Avatar3dInspect {
  const bones = (gltf.nodes ?? []).map((n) => n.name ?? '').filter(Boolean)
  const morphSet = new Set<string>()
  for (const m of gltf.meshes ?? []) {
    for (const nm of m.extras?.targetNames ?? []) morphSet.add(nm)
    for (const p of m.primitives ?? []) {
      for (const nm of p.extras?.targetNames ?? []) morphSet.add(nm)
    }
  }
  const morphs = [...morphSet]

  let triangleCount = 0
  for (const m of gltf.meshes ?? []) {
    for (const p of m.primitives ?? []) {
      const idx = p.attributes?.POSITION
      if (typeof idx === 'number' && gltf.accessors?.[idx]) {
        // 厳密な三角形数は indices が必要。POSITION 頂点数の概算は検査の上限チェックに使う。
      }
      const indices = (p.attributes as { indices?: number } | undefined)
      void indices
      const prim = p as { indices?: number }
      if (typeof prim.indices === 'number' && gltf.accessors?.[prim.indices]) {
        const count = gltf.accessors[prim.indices].count ?? 0
        triangleCount += Math.floor(count / 3)
      } else if (typeof p.attributes?.POSITION === 'number' && gltf.accessors?.[p.attributes.POSITION]) {
        const count = gltf.accessors[p.attributes.POSITION].count ?? 0
        triangleCount += Math.floor(count / 3)
      }
    }
  }

  const ext = [...(gltf.extensionsUsed ?? []), ...(gltf.extensionsRequired ?? [])]
  const hasCompression = ext.some((e) => /draco|meshopt/i.test(e))

  const missingBones = REQUIRED_BONES.filter((b) => !bones.includes(b))
  const missingMorphs = REQUIRED_MORPHS.filter((m) => !morphs.includes(m))

  return {
    bones,
    morphs,
    hasSkin: (gltf.skins?.length ?? 0) > 0,
    triangleCount,
    maxTexturePx: 0, // バイナリ解析が必要なので check スクリプト側で埋めることもある
    hasCompression,
    missingBones: [...missingBones],
    missingMorphs: [...missingMorphs],
  }
}

export function isUsableAvatar3d(info: Avatar3dInspect): boolean {
  return (
    info.hasSkin &&
    info.missingBones.length === 0 &&
    info.missingMorphs.length === 0 &&
    !info.hasCompression
  )
}
