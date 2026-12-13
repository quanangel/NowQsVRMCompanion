import { analyzeVisemes, type VisemeFrame } from './visemes'

export type LevelHandler = (rms: number, low: number, mid: number, high: number) => void
export type VisemeHandler = (shapes: Partial<Record<string, number>>) => void

let ctx: AudioContext | null = null
let levelCb: LevelHandler | null = null
let visemeCb: VisemeHandler | null = null
// seq 单调递增：标识“最新一次播放意图”。decodeAudioData 是异步的，期间若有更新的
// playWav/stopPlayback，旧的调用在解码完成后会因 seq 不匹配而放弃，避免双播/RAF 泄漏。
let seq = 0
let active: { seq: number; cancel: () => void } | null = null

function ensureContext(): AudioContext {
  if (!ctx || ctx.state === 'closed') {
    ctx = new AudioContext()
  }
  return ctx
}

// 浏览器自动播放策略：首次用户交互后恢复音频上下文
if (typeof window !== 'undefined') {
  window.addEventListener(
    'pointerdown',
    () => {
      if (ctx && ctx.state === 'suspended') void ctx.resume()
    },
    { passive: true },
  )
}

function base64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return bytes
}

/**
 * 播放 base64 WAV。优先用离线音素分析（共振峰 → 元音口型）驱动 LipSync；
 * 分析失败/不可用时退回 AnalyserNode 频段能量。
 * 返回的 Promise 在播放结束/被打断时 resolve。并发调用时只有最新一次真正出声。
 */
export async function playWav(
  base64: string,
  volume: number,
  onLevel: LevelHandler,
  onEnded?: () => void,
  onViseme?: VisemeHandler,
): Promise<void> {
  const mySeq = ++seq
  // 打断上一条播放（resolve 其 Promise），但不动 seq。
  if (active) {
    const prev = active
    active = null
    prev.cancel()
  }

  const ac = ensureContext()
  void ac.resume()
  const bytes = base64ToBytes(base64)
  const copy = new ArrayBuffer(bytes.byteLength)
  new Uint8Array(copy).set(bytes)
  const buffer = await ac.decodeAudioData(copy)

  // 解码期间已被更新的播放/停止取代：放弃本次（Promise 直接 resolve）。
  if (mySeq !== seq) return

  // WAV 已解码：先做一次离线音素分析，播放时按时间轴查表。
  let frames: VisemeFrame[] = []
  if (onViseme) {
    try {
      frames = analyzeVisemes(buffer)
    } catch {
      frames = []
    }
  }

  const src = ac.createBufferSource()
  src.buffer = buffer
  const analyser = ac.createAnalyser()
  analyser.fftSize = 1024
  const gain = ac.createGain()
  gain.gain.value = Math.max(0, Math.min(1, volume / 100))
  src.connect(analyser)
  analyser.connect(gain)
  gain.connect(ac.destination)

  levelCb = onLevel
  visemeCb = frames.length > 0 ? (onViseme ?? null) : null
  const data = new Uint8Array(analyser.fftSize)
  const freq = new Uint8Array(analyser.frequencyBinCount)
  let frameIndex = 0

  const band = (from: number, to: number): number => {
    let sum = 0
    const end = Math.min(to, freq.length)
    for (let i = from; i < end; i++) sum += freq[i]
    return end > from ? sum / (end - from) / 255 : 0
  }

  // 本次播放私有的 RAF 句柄与结束标志，杜绝跨调用覆盖/泄漏。
  let rafId = 0
  let finished = false
  let startedAt = 0
  const tick = () => {
    if (visemeCb) {
      // 音素时间轴：按当前播放位置插值查表（帧间 10ms，口型已在分析阶段平滑）。
      const elapsed = Math.max(0, ac.currentTime - startedAt)
      while (frameIndex + 1 < frames.length && frames[frameIndex + 1].t <= elapsed) frameIndex++
      while (frameIndex > 0 && frames[frameIndex].t > elapsed) frameIndex--
      visemeCb(frames[frameIndex]?.shapes ?? {})
    } else {
      analyser.getByteTimeDomainData(data)
      analyser.getByteFrequencyData(freq)
      let sum = 0
      for (let i = 0; i < data.length; i++) {
        const x = (data[i] - 128) / 128
        sum += x * x
      }
      // fftSize=1024 @48kHz ≈ 47Hz/bin：低频 1-10、中频 10-43、高频 43-128
      levelCb?.(Math.sqrt(sum / data.length), band(1, 10), band(10, 43), band(43, 128))
    }
    rafId = requestAnimationFrame(tick)
  }

  await new Promise<void>((resolve) => {
    const cleanup = (natural: boolean) => {
      if (finished) return
      finished = true
      cancelAnimationFrame(rafId)
      rafId = 0
      try {
        src.onended = null
        src.stop()
      } catch {
        /* already stopped */
      }
      try {
        src.disconnect()
        analyser.disconnect()
        gain.disconnect()
      } catch {
        /* ignore */
      }
      if (active && active.seq === mySeq) active = null
      levelCb?.(0, 0, 0, 0)
      visemeCb?.({})
      levelCb = null
      visemeCb = null
      if (natural) onEnded?.()
      resolve()
    }
    src.onended = () => cleanup(true)
    active = { seq: mySeq, cancel: () => cleanup(false) }
    startedAt = ac.currentTime
    src.start()
    tick()
  })
}

export function stopPlayback(): void {
  seq++ // 使正在解码的 playWav 失效
  if (active) {
    const prev = active
    active = null
    prev.cancel()
  } else {
    levelCb?.(0, 0, 0, 0)
    visemeCb?.({})
    levelCb = null
    visemeCb = null
  }
}