import type { ExpressionCtrl } from './ExpressionCtrl'

/**
 * MVP 口型：TTS 播放期间用复合正弦驱动嘴部开合（音量驱动留待后续音频分析），
 * 开合带平滑过渡，说话结束自然闭嘴。
 */
export class LipSync {
  private mouth = 0

  constructor(private readonly expr: ExpressionCtrl) {}

  update(t: number, dt: number, speaking: boolean) {
    const target = speaking
      ? 0.15 + 0.42 * Math.abs(Math.sin(t * 7.3) * Math.sin(t * 2.6 + 1.3))
      : 0
    this.mouth += (target - this.mouth) * (1 - Math.exp(-dt * 18))
    if (this.mouth < 0.001) this.mouth = 0
    this.expr.setMouth(this.mouth)
  }
}