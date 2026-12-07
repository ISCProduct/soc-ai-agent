import { inspectAvatar3dGltf, isUsableAvatar3d } from '@/lib/interview/avatar3d-params'

describe('inspectAvatar3dGltf', () => {
  it('必須の骨・表情が揃っていれば usable', () => {
    const info = inspectAvatar3dGltf({
      nodes: [
        { name: 'Chest', children: [1] },
        { name: 'Neck', children: [2] },
        { name: 'Head', children: [3, 4] },
        { name: 'LeftEye' },
        { name: 'RightEye' },
      ],
      skins: [{}],
      meshes: [{
        extras: { targetNames: ['aa', 'ih', 'ou', 'ee', 'oh', 'blinkLeft', 'blinkRight'] },
        primitives: [{ attributes: { POSITION: 0 }, targets: [{}, {}, {}, {}, {}, {}, {}] }],
      }],
      accessors: [{ count: 300 }],
    })
    expect(info.missingBones).toEqual([])
    expect(info.missingMorphs).toEqual([])
    expect(isUsableAvatar3d(info)).toBe(true)
  })

  it('表情が欠けると失敗', () => {
    const info = inspectAvatar3dGltf({
      nodes: [
        { name: 'Chest' }, { name: 'Neck' }, { name: 'Head' },
        { name: 'LeftEye' }, { name: 'RightEye' },
      ],
      skins: [{}],
      meshes: [{ extras: { targetNames: ['aa'] }, primitives: [{ attributes: {} }] }],
    })
    expect(info.missingMorphs.length).toBeGreaterThan(0)
    expect(isUsableAvatar3d(info)).toBe(false)
  })
})
