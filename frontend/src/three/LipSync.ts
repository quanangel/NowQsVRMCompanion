import type { ExpressionCtrl } from './ExpressionCtrl'

export type MouthShape = 'aa' | 'ih' | 'ou' | 'ee' | 'oh'

/**
 * 口型：由播放端频段能量映射到多个元音形态（aa/ih/ou/ee/oh），
 * 每个形态独立平滑过渡，静音时自然闭嘴。
 */
export class LipSync {
  private current: Record<string, number> = {}
  private target: Record<string, number> = {}

  constructor(private readonly expr: ExpressionCtrl) {}

  setShapes(shapes: Partial<Record<MouthShape, number>>) {
    this.target = {}
    for (const [key, value] of Object.entries(shapes)) {
      const v = Number(value)
      if (!Number.isFinite(v) || v <= 0) continue
      this.target[key] = Math.min(1, v)
    }
  }

  update(dt: number) {
    const k = 1 - Math.exp(-dt * 22)
    const keys = new Set([...Object.keys(this.current), ...Object.keys(this.target)])
    for (const key of keys) {
      const t = this.target[key] ?? 0
      const c = this.current[key] ?? 0
      this.current[key] = Math.abs(t - c) < 0.002 ? t : c + (t - c) * k
    }
    this.expr.setMouthShapes(this.current)
  }
}