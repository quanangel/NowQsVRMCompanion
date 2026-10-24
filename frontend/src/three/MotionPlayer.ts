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

/**
 * 程序化动作播放器：
 *   nod   点头（头部俯仰）
 *   shake 摇头（头部偏航）
 *   wave  挥手（右臂抬起 + 前臂摆动）
 *   cheer 欢呼（双臂上举 + 轻微跳动的躯干摆动）
 */
export class MotionPlayer {
  private queue: string[] = []
  private active: Motion | null = null

  private head: THREE.Object3D | null
  private neck: THREE.Object3D | null
  private rightUpperArm: THREE.Object3D | null
  private rightLowerArm: THREE.Object3D | null
  private leftUpperArm: THREE.Object3D | null
  private leftLowerArm: THREE.Object3D | null

  private headBase = new THREE.Euler()
  private neckBase = new THREE.Euler()
  private rightUpperBase = new THREE.Euler()
  private rightLowerBase = new THREE.Euler()
  private leftUpperBase = new THREE.Euler()
  private leftLowerBase = new THREE.Euler()

  constructor(vrm: VRM) {
    const h = vrm.humanoid
    this.head = h?.getNormalizedBoneNode('head') ?? null
    this.neck = h?.getNormalizedBoneNode('neck') ?? null
    this.rightUpperArm = h?.getNormalizedBoneNode('rightUpperArm') ?? null
    this.rightLowerArm = h?.getNormalizedBoneNode('rightLowerArm') ?? null
    this.leftUpperArm = h?.getNormalizedBoneNode('leftUpperArm') ?? null
    this.leftLowerArm = h?.getNormalizedBoneNode('leftLowerArm') ?? null

    this.headBase.copy(this.head?.rotation ?? new THREE.Euler())
    this.neckBase.copy(this.neck?.rotation ?? new THREE.Euler())
    this.rightUpperBase.copy(this.rightUpperArm?.rotation ?? new THREE.Euler())
    this.rightLowerBase.copy(this.rightLowerArm?.rotation ?? new THREE.Euler())
    this.leftUpperBase.copy(this.leftUpperArm?.rotation ?? new THREE.Euler())
    this.leftLowerBase.copy(this.leftLowerArm?.rotation ?? new THREE.Euler())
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

    if (!this.active) {
      return
    }

    const a = this.active
    a.time += dt
    const p = Math.min(a.time / a.duration, 1)
    const env = Math.sin(p * Math.PI)

    if (a.name === 'nod') this.nod(p, env)
    else if (a.name === 'shake') this.shake(p, env)
    else if (a.name === 'wave') this.wave(p, env)
    else if (a.name === 'cheer') this.cheer(p, env)

    if (p >= 1) {
      this.active = null
      this.restore()
    }
  }

  private nod(p: number, env: number) {
    const pitch = Math.sin(p * Math.PI * 4) * 0.14 * env
    this.applyHead(pitch, 0, 0)
  }

  private shake(p: number, env: number) {
    const yaw = Math.sin(p * Math.PI * 4) * 0.18 * env
    this.applyHead(0, yaw, 0)
  }

  private wave(p: number, env: number) {
    const raise = env
    if (this.rightUpperArm) {
      this.rightUpperArm.rotation.z = this.rightUpperBase.z + 1.15 * raise
      this.rightUpperArm.rotation.x = this.rightUpperBase.x + 0.12 * raise
    }
    if (this.rightLowerArm) {
      this.rightLowerArm.rotation.z =
        this.rightLowerBase.z + Math.sin(p * Math.PI * 6) * 0.45 * raise + 0.25 * raise
    }
    this.applyHead(0, -0.06 * env, 0.05 * env)
  }

  private cheer(p: number, env: number) {
    const raise = env
    if (this.leftUpperArm) this.leftUpperArm.rotation.z = this.leftUpperBase.z - 1.9 * raise
    if (this.rightUpperArm) this.rightUpperArm.rotation.z = this.rightUpperBase.z + 1.9 * raise
    if (this.leftLowerArm) this.leftLowerArm.rotation.z = this.leftLowerBase.z - 0.3 * raise
    if (this.rightLowerArm) this.rightLowerArm.rotation.z = this.rightLowerBase.z + 0.3 * raise
    const bounce = Math.sin(p * Math.PI * 4) * 0.05 * env
    this.applyHead(-bounce, 0, 0)
  }

  private applyHead(pitch: number, yaw: number, roll: number) {
    if (this.head) {
      this.head.rotation.x = this.headBase.x + pitch
      this.head.rotation.y = this.headBase.y + yaw
      this.head.rotation.z = this.headBase.z + roll
    }
    if (this.neck) {
      this.neck.rotation.x = this.neckBase.x + pitch * 0.4
      this.neck.rotation.y = this.neckBase.y + yaw * 0.4
    }
  }

  private restore() {
    if (this.head) this.head.rotation.copy(this.headBase)
    if (this.neck) this.neck.rotation.copy(this.neckBase)
    if (this.rightUpperArm) this.rightUpperArm.rotation.copy(this.rightUpperBase)
    if (this.rightLowerArm) this.rightLowerArm.rotation.copy(this.rightLowerBase)
    if (this.leftUpperArm) this.leftUpperArm.rotation.copy(this.leftUpperBase)
    if (this.leftLowerArm) this.leftLowerArm.rotation.copy(this.leftLowerBase)
  }
}