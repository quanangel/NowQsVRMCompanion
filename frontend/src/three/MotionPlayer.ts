import type { VRM } from '@pixiv/three-vrm'
import * as THREE from 'three'

interface Motion {
  name: string
  time: number
  duration: number
}

const DURATIONS: Record<string, number> = {
  nod: 0.9,
  shake: 1.0,
  wave: 1.5,
  cheer: 1.2,
}

const _euler = new THREE.Euler()
const _quat = new THREE.Quaternion()

/**
 * 程序化动作播放器（叠加式）：
 *   nod   点头（头部俯仰）
 *   shake 摇头（头部偏航）
 *   wave  挥手（右臂抬起 + 前臂摆动）
 *   cheer 欢呼（双臂上举 + 轻微跳动的躯干摆动）
 *
 * 不再直接改写归一化骨骼的绝对角度，而是每帧算出相对偏移，
 * 由 VRMStage 在 AnimationMixer 之后调用 apply() 叠加到当前姿态上；
 * 动作开始时记录被驱动骨骼的基准姿态，结束后写回，
 * 这样常驻 VRMA 循环（idle.vrma）可以一直播放，程序化动作只是短暂叠在上面。
 */
export class MotionPlayer {
  private queue: string[] = []
  private active: Motion | null = null

  /** VRM 0.x 与 1.0 的左右臂朝向相反，抬臂方向要跟着翻转。 */
  private readonly dir: number

  private head: THREE.Object3D | null
  private neck: THREE.Object3D | null
  private rightUpperArm: THREE.Object3D | null
  private rightLowerArm: THREE.Object3D | null
  private leftUpperArm: THREE.Object3D | null
  private leftLowerArm: THREE.Object3D | null

  /** 动作开始时被驱动骨骼的基准旋转；动作结束后写回，避免偏移逐帧累积。 */
  private readonly base = new Map<THREE.Object3D, THREE.Quaternion>()
  private applied = false

  private headPitch = 0
  private headYaw = 0
  private headRoll = 0
  private leftUpperX = 0
  private leftUpperZ = 0
  private rightUpperX = 0
  private rightUpperZ = 0
  private leftLowerZ = 0
  private rightLowerZ = 0

  constructor(vrm: VRM) {
    const h = vrm.humanoid
    this.head = h?.getNormalizedBoneNode('head') ?? null
    this.neck = h?.getNormalizedBoneNode('neck') ?? null
    this.rightUpperArm = h?.getNormalizedBoneNode('rightUpperArm') ?? null
    this.rightLowerArm = h?.getNormalizedBoneNode('rightLowerArm') ?? null
    this.leftUpperArm = h?.getNormalizedBoneNode('leftUpperArm') ?? null
    this.leftLowerArm = h?.getNormalizedBoneNode('leftLowerArm') ?? null
    const metaVersion = (vrm.meta as { metaVersion?: string } | null)?.metaVersion
    this.dir = metaVersion === '1' ? -1 : 1
  }

  isBusy(): boolean {
    return this.active !== null || this.queue.length > 0
  }

  play(name: string) {
    const n = name.toLowerCase()
    if (!(n in DURATIONS)) return
    if (this.queue.length >= 3) return
    if (this.active?.name === n) return
    this.queue.push(n)
  }

  update(dt: number) {
    if (!this.active && this.queue.length > 0) {
      const name = this.queue.shift()!
      this.active = { name, time: 0, duration: DURATIONS[name] }
    }

    this.headPitch = 0
    this.headYaw = 0
    this.headRoll = 0
    this.leftUpperX = 0
    this.leftUpperZ = 0
    this.rightUpperX = 0
    this.rightUpperZ = 0
    this.leftLowerZ = 0
    this.rightLowerZ = 0

    if (!this.active) return

    const a = this.active
    a.time += dt
    const p = Math.min(a.time / a.duration, 1)
    const env = Math.sin(p * Math.PI)

    if (a.name === 'nod') {
      this.headPitch = Math.sin(p * Math.PI * 4) * 0.14 * env
    } else if (a.name === 'shake') {
      this.headYaw = Math.sin(p * Math.PI * 4) * 0.18 * env
    } else if (a.name === 'wave') {
      // 右臂先抬到接近水平，再由前臂来回摆动
      this.rightUpperZ = 1.15 * this.dir * env
      this.rightUpperX = 0.12 * env
      this.rightLowerZ = (Math.sin(p * Math.PI * 6) * 0.45 + 0.25) * this.dir * env
      this.headYaw = -0.06 * env
      this.headRoll = 0.05 * env
    } else if (a.name === 'cheer') {
      // 双臂上举
      this.leftUpperZ = -1.9 * this.dir * env
      this.rightUpperZ = 1.9 * this.dir * env
      this.leftLowerZ = -0.3 * this.dir * env
      this.rightLowerZ = 0.3 * this.dir * env
      const bounce = Math.sin(p * Math.PI * 4) * 0.05 * env
      this.headPitch = -bounce
    }

    if (p >= 1) this.active = null
  }

  /** 在 AnimationMixer / IdleDriver 更新后，把偏移叠加到归一化骨骼上（VRMStage 每帧调用）。 */
  apply() {
    if (!this.active) {
      if (this.applied) this.restore()
      return
    }

    if (!this.applied) {
      this.base.clear()
      for (const bone of [
        this.head,
        this.neck,
        this.leftUpperArm,
        this.rightUpperArm,
        this.leftLowerArm,
        this.rightLowerArm,
      ]) {
        if (bone) this.base.set(bone, bone.quaternion.clone())
      }
      this.applied = true
    }

    this.compose(this.head, this.headPitch, this.headYaw, this.headRoll)
    this.compose(this.neck, this.headPitch * 0.4, this.headYaw * 0.4, 0)
    this.compose(this.leftUpperArm, this.leftUpperX, 0, this.leftUpperZ)
    this.compose(this.rightUpperArm, this.rightUpperX, 0, this.rightUpperZ)
    this.compose(this.leftLowerArm, 0, 0, this.leftLowerZ)
    this.compose(this.rightLowerArm, 0, 0, this.rightLowerZ)
  }

  private compose(bone: THREE.Object3D | null, x: number, y: number, z: number) {
    if (!bone) return
    const base = this.base.get(bone)
    if (!base) return
    bone.quaternion.copy(base).multiply(_quat.setFromEuler(_euler.set(x, y, z, 'YXZ')))
  }

  private restore() {
    for (const [bone, q] of this.base) bone.quaternion.copy(q)
    this.base.clear()
    this.applied = false
  }
}
