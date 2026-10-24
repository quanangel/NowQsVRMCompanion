import type { VRM } from '@pixiv/three-vrm'

const EMOTIONS = ['happy', 'angry', 'sad', 'relaxed', 'surprised']

/**
 * 表情控制器：情绪权重平滑过渡 + 定时衰减，嘴部形态由 LipSync 写入。
 */
export class ExpressionCtrl {
  private targets: Record<string, number> = {}
  private currents: Record<string, number> = {}
  private decayTimer = 0
  private mouth = 0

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
    this.mouth = Math.max(0, Math.min(1, value))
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
      em.setValue('aa', this.mouth)
    }
  }
}
