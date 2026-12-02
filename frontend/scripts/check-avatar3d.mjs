/**
 * 3D面接官 .glb が仕様の骨・表情を持つかを調べる（SOCAIAGENT-749）。
 *
 *   npm run check:avatar3d -- public/avatar3d/interviewers/male.glb
 *
 * glTF の JSON チャンクだけを読む（3Dライブラリ不要）。
 */
import { readFileSync, existsSync, readdirSync, statSync } from 'node:fs'
import { basename, join } from 'node:path'
import {
  inspectAvatar3dGltf,
  isUsableAvatar3d,
  MAX_AVATAR3D_BYTES,
  MAX_TRIANGLES,
} from '../lib/interview/avatar3d-params.ts'

const DEFAULT_DIR = 'public/avatar3d/interviewers'

function readGltfJson(path) {
  const buf = readFileSync(path)
  if (buf.length < 20) throw new Error('ファイルが小さすぎます')
  const magic = buf.readUInt32LE(0)
  if (magic !== 0x46546c67) {
    return JSON.parse(buf.toString('utf8'))
  }
  const chunkLen = buf.readUInt32LE(12)
  const chunkType = buf.readUInt32LE(16)
  // JSON chunk type = 0x4E4F534A
  if (chunkType !== 0x4e4f534a) throw new Error('先頭チャンクが JSON ではありません')
  return JSON.parse(buf.subarray(20, 20 + chunkLen).toString('utf8'))
}

function report(path) {
  const size = statSync(path).size
  let info
  try {
    info = inspectAvatar3dGltf(readGltfJson(path))
  } catch (e) {
    console.log(`\n✗ ${basename(path)}: 読めません — ${e.message}`)
    return false
  }

  const problems = []
  if (size > MAX_AVATAR3D_BYTES) problems.push(`容量 ${size} bytes > ${MAX_AVATAR3D_BYTES}`)
  if (!info.hasSkin) problems.push('骨格(skin)が無い')
  if (info.missingBones.length) problems.push(`骨が欠けている: ${info.missingBones.join(', ')}`)
  if (info.missingMorphs.length) problems.push(`表情が欠けている: ${info.missingMorphs.join(', ')}`)
  if (info.triangleCount > MAX_TRIANGLES) problems.push(`三角形 ${info.triangleCount} > ${MAX_TRIANGLES}`)
  if (info.hasCompression) problems.push('Draco / meshopt 圧縮は使えない')

  const ok = problems.length === 0 && isUsableAvatar3d(info)
  console.log(`\n${ok ? '✓' : '✗'} ${basename(path)} (${size} bytes)`)
  console.log(`    骨     : ${info.bones.filter((b) => ['Chest', 'Neck', 'Head', 'LeftEye', 'RightEye'].includes(b)).join(', ') || '―'}`)
  console.log(`    表情   : ${info.morphs.join(', ') || '―'}`)
  console.log(`    三角形 : ${info.triangleCount}`)
  if (problems.length) {
    console.log('    足りないもの:')
    for (const p of problems) console.log(`      - ${p}`)
  }
  return ok
}

function expandTargets(paths) {
  const out = []
  for (const p of paths) {
    if (!existsSync(p)) continue
    if (statSync(p).isDirectory()) {
      out.push(...readdirSync(p).filter((f) => /\.glb$/i.test(f)).map((f) => join(p, f)))
    } else if (/\.glb$/i.test(p)) {
      out.push(p)
    }
  }
  return out
}

const args = process.argv.slice(2)
const targets = expandTargets(args.length > 0 ? args : [DEFAULT_DIR])

if (targets.length === 0) {
  console.log(`${DEFAULT_DIR} に .glb がありません。制作仕様のパスに配置してください。`)
  process.exit(1)
}

let allOk = true
for (const t of targets) allOk = report(t) && allOk
process.exit(allOk ? 0 : 1)
