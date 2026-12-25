import * as THREE from 'three'
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader'
import type { GLTF } from 'three/examples/jsm/loaders/GLTFLoader'
import { VRMLoaderPlugin, VRMUtils, type VRM } from '@pixiv/three-vrm'
import { ExpressionCtrl } from './ExpressionCtrl'
import { IdleDriver } from './IdleDriver'
import { MotionPlayer } from './MotionPlayer'
import { LipSync, type MouthShape } from './LipSync'
import { AnimationPlayer } from './AnimationPlayer'
import { t } from '../i18n'
import { HIT_CELL, maskBytes, setMaskBit, type HitMaskData } from '../hitMask'

const TARGET_FPS = 30
const HIT_MASK_INTERVAL = 200
const HIT_MASK_ALPHA = 12
/** motions 目录里同名的 idle.vrma 作为常驻循环播放，代替僵硬的静止站姿。 */
const AMBIENT_MOTION = 'idle'

export class VRMStage {
  readonly renderer: THREE.WebGLRenderer
  readonly scene: THREE.Scene
  readonly camera: THREE.PerspectiveCamera

  private vrm: VRM | null = null
  private expr: ExpressionCtrl | null = null
  private idle: IdleDriver | null = null
  private motion: MotionPlayer | null = null
  private anim: AnimationPlayer | null = null
  private lip: LipSync | null = null

  // .vrma 动作库：文件名 → 缓存 clip；加载失败回退内置程序化动作。
  private motionFiles = new Map<string, string>()
  private motionLoader: ((file: string) => Promise<ArrayBuffer>) | null = null
  private motionClips = new Map<string, THREE.AnimationClip>()
  private motionGen = 0
  // 播放请求序号：异步读取/解析期间来了更新的动作请求时，丢弃旧请求。
  private motionSeq = 0
  // 常驻循环（idle.vrma）加载序号：动作库刷新/换模型时丢弃过期加载。
  private ambientSeq = 0

  private clock = new THREE.Clock()
  private lookTarget = new THREE.Object3D()
  private lookX = 0
  private lookY = 0
  private modelHeight = 1.5
  private fitBox: THREE.Box3 | null = null
  private view = { scale: 1, yaw: 0, pitch: 0 }
  private speaking = false

  private raf = 0
  private lastFrame = 0
  private running = false
  private resizeObserver: ResizeObserver | null = null

  // 主窗透明区域穿透用的模型轮廓位图：在渲染同帧从 WebGL 画布降采样读取 alpha。
  private hitCols = 0
  private hitRows = 0
  private hitBits = new Uint8Array(0)
  private lastMaskAt = 0
  private maskCanvas: HTMLCanvasElement | null = null
  private maskCtx: CanvasRenderingContext2D | null = null

  constructor(private readonly canvas: HTMLCanvasElement) {
    this.renderer = new THREE.WebGLRenderer({
      canvas,
      alpha: true,
      antialias: true,
      premultipliedAlpha: true,
    })
    this.renderer.setClearColor(0x000000, 0)
    this.renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
    // 兼容 three < r152（旧版 WebGL1 路径）：老版本没有 outputColorSpace/SRGBColorSpace，
    // 对应字段为 outputEncoding/sRGBEncoding。
    const rendererAny = this.renderer as unknown as Record<string, unknown>
    const threeAny = THREE as unknown as Record<string, unknown>
    // 旧版 three 的“传统光照”会把灯光强度再乘一次 π（r137 默认 physicallyCorrectLights=false，
    // r152–r164 为 useLegacyLights=true），配合 MToon（BRDF_Lambert 已除以 π）会整体过曝泛白。
    // 显式切到物理光照换算（scaleFactor=1），与新版 three 默认行为保持一致。
    if ('physicallyCorrectLights' in rendererAny) {
      rendererAny.physicallyCorrectLights = true
    } else if ('useLegacyLights' in rendererAny) {
      rendererAny.useLegacyLights = false
    }
    if (threeAny.SRGBColorSpace !== undefined && 'outputColorSpace' in rendererAny) {
      rendererAny.outputColorSpace = threeAny.SRGBColorSpace
    } else if (threeAny.sRGBEncoding !== undefined && 'outputEncoding' in rendererAny) {
      rendererAny.outputEncoding = threeAny.sRGBEncoding
    }

    this.scene = new THREE.Scene()
    this.scene.add(this.lookTarget)

    this.camera = new THREE.PerspectiveCamera(30, 1, 0.1, 20)
    this.camera.position.set(0, 1.35, 1.95)
    this.camera.lookAt(0, 1.3, 0)

    const dir = new THREE.DirectionalLight(0xffffff, Math.PI)
    dir.position.set(1, 2, 1.5)
    this.scene.add(dir)
    this.scene.add(new THREE.AmbientLight(0xffffff, 0.6))

    this.resize()
    this.resizeObserver = new ResizeObserver(() => this.resize())
    this.resizeObserver.observe(canvas)
  }

  async loadFromArrayBuffer(buffer: ArrayBuffer): Promise<void> {
    const loader = new GLTFLoader()
    loader.register((parser) => new VRMLoaderPlugin(parser))
    const gltf = await new Promise<GLTF>((resolve, reject) => {
      loader.parse(buffer, '', resolve, reject)
    })
    const vrm = gltf.userData.vrm as VRM | undefined
    if (!vrm) {
      throw new Error(t('main.invalidVrm'))
    }

    VRMUtils.removeUnnecessaryVertices(gltf.scene)
    VRMUtils.combineSkeletons(gltf.scene)
    VRMUtils.rotateVRM0(vrm)

    gltf.scene.traverse((obj) => {
      obj.frustumCulled = false
    })

    this.motionGen++
    this.disposeVRM()

    const box = new THREE.Box3().setFromObject(vrm.scene)
    const center = box.getCenter(new THREE.Vector3())
    vrm.scene.position.x -= center.x
    vrm.scene.position.z -= center.z
    vrm.scene.position.y -= box.min.y

    this.scene.add(vrm.scene)
    this.vrm = vrm
    this.lastMaskAt = 0

    this.applyRestPose(vrm)
    vrm.update(0)
    vrm.scene.updateMatrixWorld(true)

    const fitted = this.computePosedBox()
    this.fitBox = fitted.clone()
    this.frameCamera(fitted)

    this.expr = new ExpressionCtrl(vrm)
    this.motion = new MotionPlayer(vrm)
    this.anim = new AnimationPlayer(vrm)
    this.idle = new IdleDriver(vrm)
    this.lip = new LipSync(this.expr)
    this.motionClips.clear()
    this.ensureAmbient()

    if (vrm.lookAt) {
      vrm.lookAt.target = this.lookTarget
    }
    this.updateLookTarget()

    this.clock.start()

    window.setTimeout(() => this.greet(), 600)
  }

  /** 应用显示大小与观察角度（来自设置面板）。 */
  setView(v: { scale?: number; yaw?: number; pitch?: number }) {
    this.view = {
      scale: v.scale ?? 1,
      yaw: v.yaw ?? 0,
      pitch: v.pitch ?? 0,
    }
    if (this.fitBox) this.frameCamera(this.fitBox)
    this.lastMaskAt = 0
  }

  /** 最近一次采样的模型轮廓交互掩码（供 App 合并 DOM 控件矩形后上报宿主）。 */
  getHitMask(): HitMaskData | null {
    if (this.hitCols <= 0 || this.hitRows <= 0) return null
    return { cols: this.hitCols, rows: this.hitRows, bits: this.hitBits }
  }

  /** 加载完成后的问候：开心表情 + 挥手（有 wave.vrma 时优先用动作文件）。 */
  greet() {
    this.expr?.setEmotion('happy')
    this.playMotion('wave')
  }

  /** 空闲打盹：低头闭眼慢呼吸。 */
  startNap() {
    if (!this.vrm) return
    this.idle?.setSleeping(true)
    this.expr?.setEmotion('relaxed')
  }

  /** 醒来：睁眼、抬头、点头打招呼。 */
  wake() {
    if (!this.vrm) return
    this.idle?.setSleeping(false)
    this.expr?.setEmotion('happy')
    this.playMotion('nod')
  }

  isNapping(): boolean {
    return this.idle?.isSleeping() ?? false
  }

  /** 点击模型时的回应：开心表情 + 点头。 */
  react() {
    if (this.isNapping()) {
      this.wake()
      return
    }
    this.expr?.setEmotion('happy')
    this.playMotion('nod')
  }

  hasModel(): boolean {
    return this.vrm !== null
  }

  setEmotion(name?: string) {
    this.expr?.setEmotion(name)
  }

  /** 注入动作库：files 来自 motions 目录，loader 按文件读取 ArrayBuffer。 */
  setMotionLibrary(files: string[], loader: (file: string) => Promise<ArrayBuffer>) {
    this.motionFiles.clear()
    for (const file of files) {
      if (!file.toLowerCase().endsWith('.vrma')) continue
      const stem = file.slice(0, -5).toLowerCase()
      if (stem) this.motionFiles.set(stem, file)
    }
    this.motionLoader = loader
    this.motionClips.clear()
    this.motionSeq++
    if (!this.anim || !this.vrm) return
    if (this.motionFiles.has(AMBIENT_MOTION)) {
      // 旧循环继续播放直到新文件加载完成再交叉替换，避免刷新时闪回静止姿态
      this.ensureAmbient()
    } else if (this.anim.hasAmbient()) {
      this.dropAmbient()
    }
  }

  /** 把 motions 里的 idle.vrma 加载为常驻循环动作；失败时静默回退到程序化待机。 */
  private ensureAmbient() {
    const file = this.motionFiles.get(AMBIENT_MOTION)
    const anim = this.anim
    const loader = this.motionLoader
    if (!file || !anim || !loader) return
    const gen = this.motionGen
    const req = ++this.ambientSeq
    void (async () => {
      let clip = this.motionClips.get(AMBIENT_MOTION)
      if (!clip) {
        const buffer = await loader(file)
        if (!buffer || gen !== this.motionGen || req !== this.ambientSeq) return
        clip = await anim.load(buffer)
        if (gen !== this.motionGen || req !== this.ambientSeq) return
        this.motionClips.set(AMBIENT_MOTION, clip)
      }
      if (gen !== this.motionGen || req !== this.ambientSeq || this.anim !== anim) return
      anim.setAmbient(clip)
      this.idle?.setClipHead(true)
    })().catch((e) => {
      console.warn(`vrma ambient ${file} failed, fallback to procedural idle:`, e)
    })
  }

  /** 移除常驻循环并回到程序化待机姿态。 */
  private dropAmbient() {
    this.ambientSeq++
    this.anim?.clearAmbient()
    this.idle?.setClipHead(false)
    if (this.vrm && !(this.anim?.isBusy() ?? false)) {
      this.vrm.humanoid?.resetNormalizedPose()
      this.applyRestPose(this.vrm)
    }
  }

  /**
   * 播放动作：同名 .vrma 存在时用 VRMA；否则走内置程序化动作。
   * 动作文件加载失败时自动回退，不影响对话标签。
   */
  playMotion(name: string) {
    const n = name.toLowerCase().replace(/\.vrma$/i, '').trim()
    if (!n) return
    if (n === AMBIENT_MOTION && this.anim) {
      // idle 由常驻循环承担：触发 idle 只是结束当前动作、淡回常驻循环
      if (this.anim.hasAmbient()) {
        this.motionSeq++
        this.anim.stopActive()
      } else if (this.motionFiles.has(AMBIENT_MOTION)) {
        this.ensureAmbient()
      }
      return
    }
    const req = ++this.motionSeq
    const file = this.motionFiles.get(n)
    if (file && this.anim && this.motionLoader) {
      void this.playAnimation(n, file, req).catch((e) => {
        if (req !== this.motionSeq) return
        console.warn(`vrma motion ${file} failed, fallback to procedural:`, e)
        this.motion?.play(n)
      })
      return
    }
    if (this.anim?.isBusy()) return
    this.motion?.play(n)
  }

  private async playAnimation(name: string, file: string, req: number) {
    const gen = this.motionGen
    const cached = this.motionClips.get(name)
    if (cached) {
      if (req === this.motionSeq) this.anim?.play(cached)
      return
    }
    const buffer = await this.motionLoader?.(file)
    if (!buffer || gen !== this.motionGen || req !== this.motionSeq || !this.anim) return
    const clip = await this.anim.load(buffer)
    if (gen !== this.motionGen || req !== this.motionSeq || !this.anim) return
    this.motionClips.set(name, clip)
    this.anim.play(clip)
  }

  /** 离线音素分析出的多口型权重（aa/ih/ou/ee/oh）。 */
  setMouthShapes(shapes: Partial<Record<string, number>>) {
    this.lip?.setShapes(shapes as Partial<Record<MouthShape, number>>)
  }

  setSpeaking(speaking: boolean) {
    this.speaking = speaking
    if (!speaking) this.lip?.setShapes({})
  }

  /** 由音频 RMS + 低/中/高频段能量驱动多口型（元音近似）。 */
  setMouthBands(rms: number, low: number, mid: number, high: number) {
    const total = low + mid + high + 1e-6
    const amp = Math.max(0, Math.min(1, rms * 3.2))
    if (amp < 0.02) {
      this.lip?.setShapes({})
      return
    }
    const fl = low / total
    const fm = mid / total
    const fh = high / total
    this.lip?.setShapes({
      aa: amp * (0.35 + 0.65 * fl),
      oh: amp * (0.35 * fl),
      ee: amp * (0.25 + 0.5 * fh),
      ih: amp * (0.4 * fm),
      ou: amp * (0.3 * fl * (1 - fh)),
    })
  }

  setLookAt(nx: number, ny: number) {
    this.lookX = Math.max(-1, Math.min(1, nx))
    this.lookY = Math.max(-1, Math.min(1, ny))
    this.idle?.setLook(this.lookX, this.lookY)
  }

  start() {
    if (this.running) return
    this.running = true
    this.lastFrame = performance.now()
    const tick = (now: number) => {
      if (!this.running) return
      this.raf = requestAnimationFrame(tick)
      if (now - this.lastFrame < 1000 / TARGET_FPS) return
      const dt = Math.min((now - this.lastFrame) / 1000, 0.1)
      this.lastFrame = now
      this.renderFrame(dt)
    }
    this.raf = requestAnimationFrame(tick)
  }

  stop() {
    this.running = false
    cancelAnimationFrame(this.raf)
  }

  destroy() {
    this.stop()
    this.resizeObserver?.disconnect()
    this.disposeVRM()
    this.renderer.dispose()
  }

  private renderFrame(dt: number) {
    const t = this.clock.getElapsedTime()
    this.updateLookTarget()
    this.idle?.update(dt, t)
    this.motion?.update(dt)
    this.anim?.update(dt)
    // 头部跟随/打盹低头叠加在常驻循环的动画结果上；程序化动作（点头/挥手等）也叠加在最上层
    const procBusy = this.motion?.isBusy() ?? false
    if (this.anim?.isAmbientVisible() && !procBusy) this.idle?.applyLookOffset()
    this.motion?.apply()
    this.lip?.update(dt)
    this.expr?.update(dt)
    this.vrm?.update(dt)
    this.renderer.render(this.scene, this.camera)
    this.sampleHitMask(performance.now())
  }

  private sampleHitMask(now: number) {
    const vw = window.innerWidth || this.canvas.clientWidth || 1
    const vh = window.innerHeight || this.canvas.clientHeight || 1
    const cols = Math.max(1, Math.ceil(vw / HIT_CELL))
    const rows = Math.max(1, Math.ceil(vh / HIT_CELL))
    if (cols !== this.hitCols || rows !== this.hitRows) {
      this.hitCols = cols
      this.hitRows = rows
      this.hitBits = new Uint8Array(maskBytes(cols, rows))
      this.maskCanvas = null
      this.maskCtx = null
      this.lastMaskAt = 0
    }
    if (now - this.lastMaskAt < HIT_MASK_INTERVAL) return
    this.lastMaskAt = now
    const bits = new Uint8Array(maskBytes(cols, rows))
    if (!this.vrm) {
      this.hitBits = bits
      return
    }
    try {
      if (!this.maskCanvas) {
        this.maskCanvas = document.createElement('canvas')
        this.maskCtx = this.maskCanvas.getContext('2d')
      }
      if (!this.maskCtx) return
      if (this.maskCanvas.width !== cols || this.maskCanvas.height !== rows) {
        this.maskCanvas.width = cols
        this.maskCanvas.height = rows
      }
      this.maskCtx.clearRect(0, 0, cols, rows)
      this.maskCtx.drawImage(this.canvas, 0, 0, cols, rows)
      const data = this.maskCtx.getImageData(0, 0, cols, rows).data
      for (let y = 0; y < rows; y++) {
        for (let x = 0; x < cols; x++) {
          if (data[(y * cols + x) * 4 + 3] >= HIT_MASK_ALPHA) {
            setMaskBit(bits, cols, x, y)
          }
        }
      }
    } catch {
      // 画布读取失败时按全透明处理（仅保留 DOM 控件可交互）
    }
    this.hitBits = bits
  }

  private updateLookTarget() {
    const y = this.modelHeight * 0.95
    const yaw = THREE.MathUtils.degToRad(this.view.yaw)
    const lx = this.lookX * 1.2
    const lz = 1.1
    const x = lx * Math.cos(yaw) + lz * Math.sin(yaw)
    const z = -lx * Math.sin(yaw) + lz * Math.cos(yaw)
    this.lookTarget.position.set(x, y - this.lookY * 0.7, z)
  }

  /** 将模型从 T-pose 摆成自然站姿（手臂下垂、微屈肘）。 */
  private applyRestPose(vrm: VRM) {
    const h = vrm.humanoid
    if (!h) return
    // VRM 0.x 模型空间面向 -Z、左臂在 -X；VRM 1.0 面向 +Z、左臂在 +X。
    // 同样用绕 Z 轴旋转放下手臂，两个版本方向相反。
    const metaVersion = (vrm.meta as { metaVersion?: string } | null)?.metaVersion
    const dir = metaVersion === '1' ? -1 : 1
    const setZ = (name: string, z: number) => {
      const node = h.getNormalizedBoneNode(name as never)
      if (node) node.rotation.z = z * dir
    }
    setZ('leftUpperArm', 1.25)
    setZ('rightUpperArm', -1.25)
    setZ('leftLowerArm', 0.08)
    setZ('rightLowerArm', -0.08)
    const leftShoulder = h.getNormalizedBoneNode('leftShoulder' as never)
    const rightShoulder = h.getNormalizedBoneNode('rightShoulder' as never)
    if (leftShoulder) leftShoulder.rotation.z = 0.06 * dir
    if (rightShoulder) rightShoulder.rotation.z = -0.06 * dir
  }

  /** 按当前骨骼姿态计算包围盒（SkinnedMesh 需重新计算，不能用绑定姿态）。 */
  private computePosedBox(): THREE.Box3 {
    const box = new THREE.Box3()
    if (!this.vrm) return box
    this.vrm.scene.updateMatrixWorld(true)
    const v = new THREE.Vector3()
    this.vrm.scene.traverse((obj) => {
      const skinned = obj as THREE.SkinnedMesh & {
        computeBoundingBox?: () => void
        boneTransform?: (index: number, target: THREE.Vector3) => THREE.Vector3
      }
      if (skinned.isSkinnedMesh) {
        if (typeof skinned.computeBoundingBox === 'function') {
          skinned.computeBoundingBox()
          if (skinned.boundingBox) {
            box.union(skinned.boundingBox.clone().applyMatrix4(skinned.matrixWorld))
          }
          return
        }
        // three < r142 的 SkinnedMesh 没有 computeBoundingBox：采样蒙皮后的顶点估算包围盒，
        // 避免旧版 WebGL1 兼容路径在加载模型时抛错。
        const pos = skinned.geometry?.attributes?.position
        if (pos && typeof skinned.boneTransform === 'function') {
          const step = Math.max(1, Math.floor(pos.count / 2000))
          for (let i = 0; i < pos.count; i += step) {
            v.fromBufferAttribute(pos as never, i)
            skinned.boneTransform(i, v)
            box.expandByPoint(v.applyMatrix4(skinned.matrixWorld))
          }
          return
        }
        if (skinned.geometry) {
          skinned.geometry.computeBoundingBox()
          const bb = skinned.geometry.boundingBox
          if (bb) box.union(bb.clone().applyMatrix4(skinned.matrixWorld))
        }
        return
      }
      const mesh = obj as THREE.Mesh
      if (mesh.isMesh && mesh.geometry) {
        mesh.geometry.computeBoundingBox()
        const bb = mesh.geometry.boundingBox
        if (bb) box.union(bb.clone().applyMatrix4(mesh.matrixWorld))
      }
    })
    return box
  }

  private frameCamera(box: THREE.Box3) {
    const size = box.getSize(new THREE.Vector3())
    const height = Math.max(0.5, size.y)
    const halfWidth = Math.max(size.x, size.z, 0.4) / 2
    this.modelHeight = height

    const fovV = THREE.MathUtils.degToRad(this.camera.fov)
    const fovH = 2 * Math.atan(Math.tan(fovV / 2) * this.camera.aspect)
    const margin = 1.12
    const distV = (height / 2) / Math.tan(fovV / 2) * margin
    const distH = halfWidth / Math.tan(fovH / 2) * margin
    const scale = THREE.MathUtils.clamp(this.view.scale || 1, 0.3, 3)
    const dist = Math.max(distV, distH) / scale

    const yaw = THREE.MathUtils.degToRad(this.view.yaw)
    const pitch = THREE.MathUtils.degToRad(this.view.pitch)
    const centerY = box.min.y + height / 2
    const x = Math.sin(yaw) * Math.cos(pitch) * dist
    const z = Math.cos(yaw) * Math.cos(pitch) * dist
    const y = centerY + Math.sin(pitch) * dist

    this.camera.position.set(x, y, z)
    this.camera.lookAt(0, centerY, 0)
    this.camera.updateProjectionMatrix()

    this.scene.updateMatrixWorld(true)
    this.updateLookTarget()
  }

  private resize() {
    const w = Math.max(1, this.canvas.clientWidth)
    const h = Math.max(1, this.canvas.clientHeight)
    this.renderer.setSize(w, h, false)
    this.camera.aspect = w / h
    this.camera.updateProjectionMatrix()
    if (this.fitBox) this.frameCamera(this.fitBox)
  }

  private disposeVRM() {
    if (!this.vrm) return
    this.lastMaskAt = 0
    this.motionGen++
    this.motionSeq++
    this.ambientSeq++
    this.anim?.dispose()
    this.scene.remove(this.vrm.scene)
    this.vrm.scene.traverse((obj) => {
      const mesh = obj as THREE.Mesh
      if (mesh.geometry) mesh.geometry.dispose()
      const material = mesh.material as THREE.Material | THREE.Material[] | undefined
      if (!material) return
      const list = Array.isArray(material) ? material : [material]
      for (const mat of list) {
        const props = Object.values(mat) as Array<{ isTexture?: boolean; dispose?: () => void }>
        for (const value of props) {
          if (value?.isTexture && typeof value.dispose === 'function') value.dispose()
        }
        mat.dispose()
      }
    })
    this.vrm = null
    this.fitBox = null
    this.expr = null
    this.idle = null
    this.motion = null
    this.anim = null
    this.lip = null
    this.motionClips.clear()
  }
}
