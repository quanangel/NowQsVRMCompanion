let ctx: AudioContext | null = null
let source: AudioBufferSourceNode | null = null
let rafId = 0
let levelCb: ((rms: number, low: number, mid: number, high: number) => void) | null = null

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
 * 播放 base64 WAV，并用 AnalyserNode 实时把 RMS 回调给调用方（驱动口型）。
 * 返回的 Promise 在播放结束/被打断时 resolve。
 */
export async function playWav(
  base64: string,
  volume: number,
  onLevel: (rms: number, low: number, mid: number, high: number) => void,
  onEnded?: () => void,
): Promise<void> {
  stopPlayback()

  const ac = ensureContext()
  void ac.resume()
  const bytes = base64ToBytes(base64)
  const copy = new ArrayBuffer(bytes.byteLength)
  new Uint8Array(copy).set(bytes)
  const buffer = await ac.decodeAudioData(copy)

  const src = ac.createBufferSource()
  src.buffer = buffer
  const analyser = ac.createAnalyser()
  analyser.fftSize = 1024
  const gain = ac.createGain()
  gain.gain.value = Math.max(0, Math.min(1, volume / 100))
  src.connect(analyser)
  analyser.connect(gain)
  gain.connect(ac.destination)

  source = src
  levelCb = onLevel
  const data = new Uint8Array(analyser.fftSize)
  const freq = new Uint8Array(analyser.frequencyBinCount)

  const band = (from: number, to: number): number => {
    let sum = 0
    const end = Math.min(to, freq.length)
    for (let i = from; i < end; i++) sum += freq[i]
    return end > from ? sum / (end - from) / 255 : 0
  }

  const tick = () => {
    analyser.getByteTimeDomainData(data)
    analyser.getByteFrequencyData(freq)
    let sum = 0
    for (let i = 0; i < data.length; i++) {
      const x = (data[i] - 128) / 128
      sum += x * x
    }
    // fftSize=1024 @48kHz ≈ 47Hz/bin：低频 1-10、中频 10-43、高频 43-128
    levelCb?.(Math.sqrt(sum / data.length), band(1, 10), band(10, 43), band(43, 128))
    rafId = requestAnimationFrame(tick)
  }

  await new Promise<void>((resolve) => {
    src.onended = () => {
      stopPlayback()
      onEnded?.()
      resolve()
    }
    src.start()
    tick()
  })
}

export function stopPlayback(): void {
  cancelAnimationFrame(rafId)
  rafId = 0
  if (source) {
    try {
      source.onended = null
      source.stop()
    } catch {
      /* already stopped */
    }
    try {
      source.disconnect()
    } catch {
      /* ignore */
    }
    source = null
  }
  levelCb?.(0, 0, 0, 0)
  levelCb = null
}