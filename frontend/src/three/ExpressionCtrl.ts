import type { VRM } from '@pixiv/three-vrm'

const EMOTIONS = ['happy', 'angry', 'sad', 'relaxed', 'surprised']

/**
 * 表情控制器：情绪权重平滑过渡 + 定时衰减，嘴部形态由 LipSync 写入。
 */
export class ExpressionCtrl {
  private targets: Record<string, number> = {}
  private currents: Record<string, number> = {}
  private decayTimer = 0
  private shapes: Record<string, number> = {}

  constructor(private readonly vrm: VRM) {}

  has(name: string): boolean {
    const em = this.vrm.expressionManager
    return !!em && name in em.expressionMap
  }

  setEmotion(name?: string) {
    this.targets = {}
    const n = (name ?? '').toLowerCase()
    if (EMOTIONS.includes(n) && this.has(n)) {
      this.targets[n] = 1
      this.decayTimer = 3
    } else {
      this.decayTimer = 0
    }
  }

  setMouth(value: number) {
    this.setMouthShapes({ aa: value })
  }

  /** 写入多口型权重（aa/ih/ou/ee/oh），模型没有的形态自动忽略。 */
  setMouthShapes(shapes: Record<string, number>) {
    this.shapes = {}
    for (const [name, value] of Object.entries(shapes)) {
      if (!this.has(name)) continue
      const v = Math.max(0, Math.min(1, Number(value) || 0))
      if (v > 0) this.shapes[name] = v
    }
  }

  update(dt: number) {
    const em = this.vrm.expressionManager
    if (!em) return

    if (this.decayTimer > 0) {
      this.decayTimer -= dt
      if (this.decayTimer <= 0) this.targets = {}
    }

    const k = 1 - Math.exp(-dt * 9)
    const names = new Set([...Object.keys(this.targets), ...Object.keys(this.currents)])
    for (const name of names) {
      if (!(name in em.expressionMap)) {
        delete this.currents[name]
        continue
      }
      const target = this.targets[name] ?? 0
      const cur = this.currents[name] ?? 0
      const next = Math.abs(target - cur) < 0.002 ? target : cur + (target - cur) * k
      this.currents[name] = next
      em.setValue(name, next)
    }

    if (this.has('aa')) {
      for (const [name, value] of Object.entries(this.shapes)) {
        em.setValue(name, value)
      }
    }
  }
}
