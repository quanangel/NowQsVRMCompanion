import * as THREE from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js'
import type { VRM } from '@pixiv/three-vrm'
import {
  VRMAnimationLoaderPlugin,
  createVRMAnimationClip,
  type VRMAnimation,
} from '@pixiv/three-vrm-animation'

const FADE = 0.25

/**
 * VRMA 动作播放器：用 AnimationMixer 播放 .vrma 骨骼动画。
 *
 * 播放期间由 mixer 覆盖归一化骨骼姿态；结束后恢复进入动作前的姿态
 * （含 applyRestPose 后的自然站姿），把控制权交还 IdleDriver/MotionPlayer。
 */
export class AnimationPlayer {
  private readonly mixer: THREE.AnimationMixer
  private current: THREE.AnimationAction | null = null
  private fading = false
  private basePose: ReturnType<VRM['humanoid']['getNormalizedPose']> | null = null
  private expressionBase = new Map<string, number>()

  constructor(private readonly vrm: VRM) {
    this.mixer = new THREE.AnimationMixer(vrm.scene)
    this.mixer.addEventListener('finished', (ev) => {
      if (this.current && ev.action === this.current) this.fadeOut()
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
    return createVRMAnimationClip(animations[0], this.vrm)
  }

  play(clip: THREE.AnimationClip) {
    this.finish()
    this.basePose = this.vrm.humanoid?.getNormalizedPose() ?? null
    this.expressionBase.clear()
    const em = this.vrm.expressionManager
    if (em) {
      for (const name of Object.keys(em.expressionMap)) {
        this.expressionBase.set(name, em.getValue(name) ?? 0)
      }
    }

    const action = this.mixer.clipAction(clip)
    action.reset()
    action.setLoop(THREE.LoopOnce, 1)
    action.clampWhenFinished = true
    action.fadeIn(FADE)
    action.play()
    this.current = action
    this.fading = false
  }

  update(dt: number) {
    if (!this.current) return
    this.mixer.update(dt)
    if (this.fading && this.current.getEffectiveWeight() <= 0.001) {
      this.finish()
    }
  }

  isBusy(): boolean {
    return this.current !== null
  }

  /** 渐隐停止；fade=false 时立即复位（换模型/销毁用）。 */
  stop(fade = true) {
    if (!this.current) return
    if (fade) {
      this.fadeOut()
    } else {
      this.finish()
    }
  }

  dispose() {
    this.finish()
    this.mixer.stopAllAction()
    this.mixer.uncacheRoot(this.vrm.scene)
  }

  private fadeOut() {
    if (!this.current || this.fading) return
    this.fading = true
    this.current.fadeOut(FADE)
  }

  private finish() {
    const action = this.current
    this.current = null
    this.fading = false
    if (action) {
      action.stop()
      this.mixer.uncacheAction(action.getClip())
    }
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
