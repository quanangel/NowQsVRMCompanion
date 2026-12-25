import type { VRM } from '@pixiv/three-vrm'
import * as THREE from 'three'

const lerp = (a: number, b: number, t: number) => a + (b - a) * t
const _euler = new THREE.Euler()
const _quat = new THREE.Quaternion()

/**
 * 待机驱动：呼吸 / 身体摆动 / 头部跟随鼠标 / 眨眼。
 * 动作播放期间（MotionPlayer 忙）让出头颈部控制权。
 * 常驻 VRMA 循环（idle.vrma）播放时由 setClipHead(true) 接管头颈，
 * 鼠标跟随改为 applyLookOffset() 在动画结果上叠加。
 */
export class IdleDriver {
  private nextBlink = 1.5 + Math.random() * 3
  private blinkTime = -1
  private blinkQueue = 0
  private clipHead = false
  private chest: THREE.Object3D | null
  private spine: THREE.Object3D | null
  private hips: THREE.Object3D | null
  private neck: THREE.Object3D | null
  private head: THREE.Object3D | null
  private leftUpperArm: THREE.Object3D | null
  private rightUpperArm: THREE.Object3D | null
  private leftLowerArm: THREE.Object3D | null
  private rightLowerArm: THREE.Object3D | null

  private chestBase = new THREE.Euler()
  private spineBase = new THREE.Euler()
  private hipsBase = new THREE.Euler()
  private neckBase = new THREE.Euler()
  private headBase = new THREE.Euler()
  private leftUpperBase = new THREE.Euler()
  private rightUpperBase = new THREE.Euler()
  private leftLowerBase = new THREE.Euler()
  private rightLowerBase = new THREE.Euler()

  private lookX = 0
  private lookY = 0
  private headYaw = 0
  private headPitch = 0
  private sleeping = false

  constructor(private readonly vrm: VRM) {
    const bones = vrm.humanoid
    this.chest = bones?.getNormalizedBoneNode('chest') ?? null
    this.spine = bones?.getNormalizedBoneNode('spine') ?? null
    this.hips = bones?.getNormalizedBoneNode('hips') ?? null
    this.neck = bones?.getNormalizedBoneNode('neck') ?? null
    this.head = bones?.getNormalizedBoneNode('head') ?? null
    this.leftUpperArm = bones?.getNormalizedBoneNode('leftUpperArm') ?? null
    this.rightUpperArm = bones?.getNormalizedBoneNode('rightUpperArm') ?? null
    this.leftLowerArm = bones?.getNormalizedBoneNode('leftLowerArm') ?? null
    this.rightLowerArm = bones?.getNormalizedBoneNode('rightLowerArm') ?? null
    this.chestBase.copy(this.chest?.rotation ?? new THREE.Euler())
    this.spineBase.copy(this.spine?.rotation ?? new THREE.Euler())
    this.hipsBase.copy(this.hips?.rotation ?? new THREE.Euler())
    this.neckBase.copy(this.neck?.rotation ?? new THREE.Euler())
    this.headBase.copy(this.head?.rotation ?? new THREE.Euler())
    this.leftUpperBase.copy(this.leftUpperArm?.rotation ?? new THREE.Euler())
    this.rightUpperBase.copy(this.rightUpperArm?.rotation ?? new THREE.Euler())
    this.leftLowerBase.copy(this.leftLowerArm?.rotation ?? new THREE.Euler())
    this.rightLowerBase.copy(this.rightLowerArm?.rotation ?? new THREE.Euler())
  }

  setLook(nx: number, ny: number) {
    this.lookX = Math.max(-1, Math.min(1, nx))
    this.lookY = Math.max(-1, Math.min(1, ny))
  }

  /** 打盹模式：低头、闭眼、慢呼吸、周期性“惊醒”点头。 */
  setSleeping(on: boolean) {
    if (this.sleeping === on) return
    this.sleeping = on
    if (!on) {
      const em = this.vrm.expressionManager
      if (em && 'blink' in em.expressionMap) em.setValue('blink', 0)
    }
  }

  isSleeping(): boolean {
    return this.sleeping
  }

  /**
   * 由常驻 VRMA 循环接管头颈（及手臂）姿态时置 true：
   * update() 只计算跟随量，不再直接写骨骼，改用 applyLookOffset() 在动画结果上叠加。
   */
  setClipHead(on: boolean) {
    this.clipHead = on
  }

  /** 在动画结果上叠加头部跟随/打盹低头的旋转（需在 mixer.update 之后、vrm.update 之前调用）。 */
  applyLookOffset() {
    if (!this.clipHead) return
    if (this.neck) {
      _euler.set(this.headPitch * 0.5, this.headYaw * 0.55, 0, 'YXZ')
      this.neck.quaternion.multiply(_quat.setFromEuler(_euler))
    }
    if (this.head) {
      _euler.set(this.headPitch * 0.5, this.headYaw * 0.45, 0, 'YXZ')
      this.head.quaternion.multiply(_quat.setFromEuler(_euler))
    }
  }

  update(dt: number, t: number) {
    if (this.sleeping) {
      this.updateSleep(dt, t)
      return
    }
    this.updateBlink(dt)

    if (this.chest) {
      this.chest.rotation.x = this.chestBase.x + Math.sin(t * 1.7) * 0.028
      this.chest.rotation.z = this.chestBase.z + Math.sin(t * 0.9) * 0.012
    }
    if (this.spine) {
      this.spine.rotation.z = this.spineBase.z + Math.sin(t * 0.45 + 0.6) * 0.014
    }
    if (this.hips) {
      this.hips.rotation.z = this.hipsBase.z + Math.sin(t * 0.45) * 0.02
    }

    if (!this.clipHead) {
      const sway = Math.sin(t * 0.5) * 0.02
      if (this.leftUpperArm) this.leftUpperArm.rotation.z = this.leftUpperBase.z + sway
      if (this.rightUpperArm) this.rightUpperArm.rotation.z = this.rightUpperBase.z - sway
      if (this.leftLowerArm) this.leftLowerArm.rotation.z = this.leftLowerBase.z + Math.sin(t * 0.5 + 0.4) * 0.015
      if (this.rightLowerArm) this.rightLowerArm.rotation.z = this.rightLowerBase.z - Math.sin(t * 0.5 + 0.4) * 0.015
    }

    const k = 1 - Math.exp(-dt * 5)
    const targetYaw = this.lookX * 0.42 + Math.sin(t * 0.33) * 0.05
    const targetPitch = -this.lookY * 0.16
    this.headYaw = lerp(this.headYaw, targetYaw, k)
    this.headPitch = lerp(this.headPitch, targetPitch, k)
    if (!this.clipHead) {
      if (this.neck) {
        this.neck.rotation.y = this.neckBase.y + this.headYaw * 0.55
        this.neck.rotation.x = this.neckBase.x + this.headPitch * 0.5
      }
      if (this.head) {
        this.head.rotation.y = this.headBase.y + this.headYaw * 0.45
        this.head.rotation.x = this.headBase.x + this.headPitch * 0.5
      }
    }
  }

  private updateSleep(dt: number, t: number) {
    const k = 1 - Math.exp(-dt * 3)

    if (this.chest) {
      this.chest.rotation.x = this.chestBase.x + Math.sin(t * 0.9) * 0.034
      this.chest.rotation.z = this.chestBase.z
    }
    if (this.spine) this.spine.rotation.z = this.spineBase.z
    if (this.hips) this.hips.rotation.z = this.hipsBase.z + Math.sin(t * 0.22) * 0.008

    const cycle = 14
    const phase = t % cycle
    let lift = 0
    if (phase > cycle - 0.9) {
      lift = Math.sin(((phase - (cycle - 0.9)) / 0.9) * Math.PI) * 0.24
    }

    const droopPitch = 0.30 + Math.sin(t * 0.25) * 0.02 - lift
    const swayYaw = Math.sin(t * 0.16) * 0.045
    this.headPitch += (droopPitch - this.headPitch) * k
    this.headYaw += (swayYaw - this.headYaw) * k

    if (!this.clipHead) {
      if (this.neck) {
        this.neck.rotation.y = this.neckBase.y + this.headYaw * 0.55
        this.neck.rotation.x = this.neckBase.x + this.headPitch * 0.5
      }
      if (this.head) {
        this.head.rotation.y = this.headBase.y + this.headYaw * 0.45
        this.head.rotation.x = this.headBase.x + this.headPitch * 0.55
      }
    }

    const em = this.vrm.expressionManager
    if (em && 'blink' in em.expressionMap) {
      const closed = 0.72 + 0.2 * Math.max(0, Math.sin(t * 0.6))
      em.setValue('blink', Math.min(1, closed))
    }
  }

  private updateBlink(dt: number) {
    const em = this.vrm.expressionManager
    if (!em || !('blink' in em.expressionMap)) return

    if (this.blinkTime < 0) {
      this.nextBlink -= dt
      if (this.nextBlink <= 0) {
        this.blinkTime = 0
        this.nextBlink = 2 + Math.random() * 4
        if (Math.random() < 0.3) this.blinkQueue = 1
      }
      return
    }

    this.blinkTime += dt
    const half = 0.05
    let value = 0
    if (this.blinkTime < half) {
      value = this.blinkTime / half
    } else if (this.blinkTime < half * 2) {
      value = 1 - (this.blinkTime - half) / half
    }
    em.setValue('blink', Math.max(0, Math.min(1, value)))

    if (this.blinkTime >= half * 2) {
      this.blinkTime = -1
      em.setValue('blink', 0)
      if (this.blinkQueue > 0) {
        this.blinkQueue--
        this.nextBlink = 0.16
      }
    }
  }
}