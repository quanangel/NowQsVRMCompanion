import * as THREE from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader'
import type { VRM } from '@pixiv/three-vrm'
import {
  VRMAnimationLoaderPlugin,
  createVRMAnimationClip,
  type VRMAnimation,
} from '@pixiv/three-vrm-animation'

const FADE = 0.25
const EPS = 0.001

/**
 * VRMA 动作播放器：用 AnimationMixer 播放 .vrma 骨骼动画。
 *
 * - 常驻循环（setAmbient）：把 idle.vrma 作为站姿底色循环播放并淡入淡出；
 * - 触发动作（play）：单次播放，结束后与常驻循环交叉淡入淡出，而不是回到僵硬的静止姿态；
 * - 没有常驻循环时保持旧行为：结束后恢复进入动作前的姿态。
 */
export class AnimationPlayer {
  private readonly mixer: THREE.AnimationMixer
  private ambient: THREE.AnimationAction | null = null
  private ambientClip: THREE.AnimationClip | null = null
  private ambientTarget: 0 | 1 = 0
  private current: THREE.AnimationAction | null = null
  private fading = false
  private retiring: THREE.AnimationAction[] = []
  private basePose: ReturnType<VRM['humanoid']['getNormalizedPose']> | null = null
  private expressionBase = new Map<string, number>()

  constructor(private readonly vrm: VRM) {
    this.mixer = new THREE.AnimationMixer(vrm.scene)
    this.mixer.addEventListener('finished', (ev) => {
      if (this.current && ev.action === this.current) this.fadeOutCurrent()
    })
  }

  /** 解析 .vrma 并生成与当前模型骨架匹配的 AnimationClip。 */
  async load(buffer: ArrayBuffer): Promise<THREE.AnimationClip> {
    const loader = new GLTFLoader()
    loader.register((parser) => new VRMAnimationLoaderPlugin(parser))
    const gltf = await loader.parseAsync(buffer, '')
    const animations = gltf.userData.vrmAnimations as VRMAnimation[] | undefined
    if (!animations?.length) {
      throw new Error('invalid .vrma: no VRM animation')
    }
    const clip = createVRMAnimationClip(animations[0], this.vrm)
    this.stripRootMotion(clip)
    return clip
  }

  /**
   * 去掉 hips 位移轨道里的水平根运动（walk 等带位移的动作），只保留原地起伏。
   * 否则播放一次角色就会走出画面，也不会自己走回来。
   */
  private stripRootMotion(clip: THREE.AnimationClip) {
    const hips = this.vrm.humanoid?.getNormalizedBoneNode('hips')
    if (!hips) return
    const track = clip.tracks.find((t) => t.name === `${hips.name}.position`)
    if (!track) return
    const n = track.times.length
    if (n < 2) return
    const v = track.values
    const dx = (v[(n - 1) * 3] - v[0]) / (n - 1)
    const dz = (v[(n - 1) * 3 + 2] - v[2]) / (n - 1)
    for (let i = 0; i < n; i++) {
      v[i * 3] -= dx * i
      v[i * 3 + 2] -= dz * i
    }
  }

  hasAmbient(): boolean {
    return this.ambient !== null
  }

  /** 常驻循环是否正在可见地驱动骨架（用于叠加头部跟随等）。 */
  isAmbientVisible(): boolean {
    return (
      this.ambient !== null &&
      this.current === null &&
      this.ambient.getEffectiveWeight() > 0.5
    )
  }

  /** 设置常驻循环动作（idle.vrma）。再次调用会交叉淡入替换旧的。 */
  setAmbient(clip: THREE.AnimationClip) {
    if (this.ambientClip === clip && this.ambient) return
    const prev = this.ambient
    const action = this.mixer.clipAction(clip)
    action.reset()
    action.setLoop(THREE.LoopRepeat, Infinity)
    action.clampWhenFinished = false
    action.enabled = true
    action.setEffectiveTimeScale(1)
    // 注意：fadeIn 是「当前 weight × 0→1 的淡入插值」，weight 必须保持 1，
    // 不能先 setEffectiveWeight(0)，否则淡入后权重永远是 0。
    action.setEffectiveWeight(1)
    action.play()
    this.ambient = action
    this.ambientClip = clip
    this.ambientTarget = 0
    if (prev && prev !== action) this.retire(prev, FADE)
    if (!this.current) this.startAmbientFadeIn(FADE)
  }

  /** 移除常驻循环（动作库不再提供 idle.vrma 时）。 */
  clearAmbient() {
    const a = this.ambient
    this.ambient = null
    this.ambientClip = null
    this.ambientTarget = 0
    if (a) {
      a.stop()
      this.mixer.uncacheAction(a.getClip())
    }
  }

  /** 播放触发动作：单次播放，结束后交叉淡回常驻循环（无循环时恢复进入前姿态）。 */
  play(clip: THREE.AnimationClip) {
    const action = this.mixer.clipAction(clip)
    const prev = this.current
    // 之前被替换、仍在淡出的同一动作：从退场队列里取回，不再重复 stop
    const ri = this.retiring.indexOf(action)
    if (ri >= 0) this.retiring.splice(ri, 1)
    if (!this.ambient && !prev) this.captureBase()

    if (prev === action) {
      // 同一动作重复触发：从头重播
      action.stopFading()
      action.reset()
      action.setEffectiveWeight(1)
      action.play()
    } else {
      if (prev) this.retire(prev, FADE)
      action.reset()
      action.setLoop(THREE.LoopOnce, 1)
      action.clampWhenFinished = true
      action.enabled = true
      action.setEffectiveTimeScale(1)
      action.setEffectiveWeight(1)
      action.fadeIn(FADE)
      action.play()
    }
    this.current = action
    this.fading = false
    this.fadeAmbientOut()
  }

  /** 渐隐停止当前动作；有常驻循环时会淡回循环。 */
  stopActive() {
    if (!this.current) return
    this.fadeOutCurrent()
  }

  update(dt: number) {
    if (!this.ambient && !this.current && this.retiring.length === 0) return
    this.mixer.update(dt)

    for (let i = this.retiring.length - 1; i >= 0; i--) {
      const a = this.retiring[i]
      if (a.getEffectiveWeight() <= EPS) {
        this.retiring.splice(i, 1)
        a.stop()
        this.mixer.uncacheAction(a.getClip())
      }
    }

    if (this.current && this.fading && this.current.getEffectiveWeight() <= EPS) {
      this.clearCurrent()
    }
  }

  isBusy(): boolean {
    return this.current !== null
  }

  dispose() {
    for (const a of this.retiring) a.stop()
    this.retiring = []
    const cur = this.current
    this.current = null
    this.fading = false
    if (cur) cur.stop()
    if (this.ambient) {
      this.ambient.stop()
      this.ambient = null
      this.ambientClip = null
    }
    this.ambientTarget = 0
    this.mixer.stopAllAction()
    this.mixer.uncacheRoot(this.vrm.scene)
  }

  private retire(action: THREE.AnimationAction, fade: number) {
    if (this.retiring.includes(action)) return
    action.fadeOut(fade)
    this.retiring.push(action)
  }

  private fadeAmbientOut() {
    const a = this.ambient
    if (!a) return
    this.ambientTarget = 0
    if (a.isRunning()) a.fadeOut(FADE)
  }

  private startAmbientFadeIn(duration: number) {
    const a = this.ambient
    if (!a) return
    if (this.ambientTarget === 1 && a.isRunning()) return
    if (!a.isRunning()) {
      a.reset()
      a.setEffectiveWeight(1)
      a.play()
    }
    a.fadeIn(duration)
    this.ambientTarget = 1
  }

  private fadeOutCurrent() {
    if (!this.current || this.fading) return
    this.fading = true
    this.current.fadeOut(FADE)
    if (this.ambient) this.startAmbientFadeIn(FADE)
  }

  private clearCurrent() {
    const action = this.current
    this.current = null
    this.fading = false
    if (action) {
      action.stop()
      this.mixer.uncacheAction(action.getClip())
    }
    if (this.ambient) {
      this.startAmbientFadeIn(FADE)
      this.basePose = null
      this.expressionBase.clear()
    } else {
      this.restoreBase()
    }
  }

  private captureBase() {
    this.basePose = this.vrm.humanoid?.getNormalizedPose() ?? null
    this.expressionBase.clear()
    const em = this.vrm.expressionManager
    if (em) {
      for (const name of Object.keys(em.expressionMap)) {
        this.expressionBase.set(name, em.getValue(name) ?? 0)
      }
    }
  }

  private restoreBase() {
    if (this.basePose && this.vrm.humanoid) {
      this.vrm.humanoid.setNormalizedPose(this.basePose)
    }
    this.basePose = null
    const em = this.vrm.expressionManager
    if (em) {
      for (const [name, value] of this.expressionBase) em.setValue(name, value)
    }
    this.expressionBase.clear()
  }
}
