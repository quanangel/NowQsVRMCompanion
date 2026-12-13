import type { MouthShape } from '../three/LipSync'

export interface VisemeFrame {
  /** 帧起点（秒，相对音频开头）。 */
  t: number
  shapes: Partial<Record<MouthShape, number>>
}

/** 分析步长（秒）：10ms 一帧，与常见音素粒度对齐。 */
export const VISEME_STEP = 0.01

const FFT_SIZE = 1024
const FFT_HALF = FFT_SIZE / 2

// 元音共振峰目标（Hz）：F1 与 F2 的粗略中心，覆盖常见中英文 TTS 音色。
const VOWELS: Array<{ shape: MouthShape; f1: number; f2: number }> = [
  { shape: 'aa', f1: 800, f2: 1200 },
  { shape: 'ee', f1: 500, f2: 2000 },
  { shape: 'ih', f1: 320, f2: 2300 },
  { shape: 'oh', f1: 520, f2: 900 },
  { shape: 'ou', f1: 350, f2: 760 },
]

const bitRev = new Uint16Array(FFT_SIZE)
for (let i = 0; i < FFT_SIZE; i++) {
  let x = i
  let r = 0
  for (let b = 0; b < 10; b++) {
    r = (r << 1) | (x & 1)
    x >>= 1
  }
  bitRev[i] = r
}

const cosTable = new Float32Array(FFT_HALF)
const sinTable = new Float32Array(FFT_HALF)
for (let i = 0; i < FFT_HALF; i++) {
  const a = (-2 * Math.PI * i) / FFT_SIZE
  cosTable[i] = Math.cos(a)
  sinTable[i] = Math.sin(a)
}

const hann = new Float32Array(FFT_SIZE)
for (let i = 0; i < FFT_SIZE; i++) {
  hann[i] = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / (FFT_SIZE - 1))
}

const re = new Float32Array(FFT_SIZE)
const im = new Float32Array(FFT_SIZE)
const mag = new Float32Array(FFT_HALF)
const smooth = new Float32Array(FFT_HALF)

function fft() {
  for (let i = 0; i < FFT_SIZE; i++) {
    const j = bitRev[i]
    if (j > i) {
      let t = re[i]
      re[i] = re[j]
      re[j] = t
      t = im[i]
      im[i] = im[j]
      im[j] = t
    }
  }
  for (let len = 2; len <= FFT_SIZE; len <<= 1) {
    const half = len >> 1
    const stride = FFT_SIZE / len
    for (let i = 0; i < FFT_SIZE; i += len) {
      for (let j = 0; j < half; j++) {
        const k = j * stride
        const c = cosTable[k]
        const s = sinTable[k]
        const a = i + j
        const b = a + half
        const tr = re[b] * c - im[b] * s
        const ti = re[b] * s + im[b] * c
        re[b] = re[a] - tr
        im[b] = im[a] - ti
        re[a] += tr
        im[a] += ti
      }
    }
  }
}

function mono(buffer: AudioBuffer): Float32Array {
  const out = new Float32Array(buffer.length)
  const channels = buffer.numberOfChannels
  for (let c = 0; c < channels; c++) {
    const data = buffer.getChannelData(c)
    for (let i = 0; i < data.length; i++) out[i] += data[i]
  }
  if (channels > 1) {
    for (let i = 0; i < out.length; i++) out[i] /= channels
  }
  return out
}

/** 在区间内取平滑谱的局部极大值作为共振峰候选。 */
function peak(hzFrom: number, hzTo: number, sampleRate: number): number {
  const binHz = sampleRate / FFT_SIZE
  const from = Math.max(2, Math.floor(hzFrom / binHz))
  const to = Math.min(FFT_HALF - 2, Math.ceil(hzTo / binHz))
  let best = 0
  let bestBin = 0
  for (let i = from; i <= to; i++) {
    const v = smooth[i]
    if (v <= best) continue
    if (smooth[i] < smooth[i - 1] || smooth[i] < smooth[i + 1]) continue
    best = v
    bestBin = i
  }
  return bestBin * binHz
}

function classify(f1: number, f2: number): Partial<Record<MouthShape, number>> {
  if (f1 <= 0 || f2 <= 0) return {}
  let bestD = Infinity
  for (const v of VOWELS) {
    const d1 = Math.log(f1 / v.f1)
    const d2 = Math.log(f2 / v.f2)
    const d = Math.sqrt(d1 * d1 + 0.55 * d2 * d2)
    if (d < bestD) bestD = d
  }
  // 以最近元音为锚，给邻近元音分配软权重，避免帧间硬切换。
  const sigma = 0.42
  let sum = 0
  const weights: Array<{ shape: MouthShape; w: number }> = []
  for (const v of VOWELS) {
    const d1 = Math.log(f1 / v.f1)
    const d2 = Math.log(f2 / v.f2)
    const d = Math.sqrt(d1 * d1 + 0.55 * d2 * d2)
    const w = Math.exp(-((d - bestD) * (d - bestD)) / (2 * sigma * sigma))
    weights.push({ shape: v.shape, w })
    sum += w
  }
  const shapes: Partial<Record<MouthShape, number>> = {}
  for (const { shape, w } of weights) {
    const v = w / sum
    if (v >= 0.12) shapes[shape] = v
  }
  return shapes
}

/**
 * 逐帧分析 WAV：短时频谱 → 共振峰峰值 → 元音（aa/ee/ih/oh/ou）软权重。
 * 纯前端实现，SAPI / OpenAI / VOICEVOX 任何来源的 WAV 都适用。
 */
export function analyzeVisemes(buffer: AudioBuffer): VisemeFrame[] {
  const sr = buffer.sampleRate
  const data = mono(buffer)
  const hop = Math.max(1, Math.round(sr * VISEME_STEP))
  if (data.length < FFT_SIZE) return []

  const frames: Array<{ t: number; rms: number; f1: number; f2: number }> = []
  for (let start = 0; start + FFT_SIZE <= data.length; start += hop) {
    let rms = 0
    for (let i = 0; i < FFT_SIZE; i++) {
      const x = data[start + i]
      rms += x * x
      re[i] = x * hann[i]
      im[i] = 0
    }
    rms = Math.sqrt(rms / FFT_SIZE)
    fft()

    for (let i = 0; i < FFT_HALF; i++) mag[i] = Math.hypot(re[i], im[i])
    for (let i = 0; i < FFT_HALF; i++) {
      let sum = 0
      let n = 0
      for (let j = i - 3; j <= i + 3; j++) {
        if (j < 0 || j >= FFT_HALF) continue
        sum += mag[j]
        n++
      }
      smooth[i] = sum / n
    }

    // F2 必须与 F1 保持间隔，避免把 F1 的谱峰尾部误判为第二共振峰。
    const f1 = peak(260, 1080, sr)
    const f2 = peak(Math.max(850, f1 + 260), 3300, sr)
    frames.push({ t: start / sr, rms, f1, f2 })
  }

  let maxRms = 0
  for (const f of frames) maxRms = Math.max(maxRms, f.rms)
  if (maxRms <= 0) return []

  // 一阶平滑：元音权重按帧做 attack/release，静音帧自然闭嘴。
  const current: Partial<Record<MouthShape, number>> = {}
  const out: VisemeFrame[] = []
  const threshold = Math.max(0.003, maxRms * 0.045)
  for (const f of frames) {
    const voiced = f.rms >= threshold && f.f1 > 0 && f.f2 > f.f1 + 180
    const target = voiced ? classify(f.f1, f.f2) : {}
    const amp = voiced ? Math.min(1, 0.45 + 0.55 * Math.sqrt(f.rms / maxRms)) : 0
    for (const shape of VOWELS.map((v) => v.shape)) {
      const goal = (target[shape] ?? 0) * amp
      const cur = current[shape] ?? 0
      const k = goal > cur ? 0.62 : 0.3
      current[shape] = Math.abs(goal - cur) < 0.005 ? goal : cur + (goal - cur) * k
    }
    const shapes: Partial<Record<MouthShape, number>> = {}
    for (const shape of VOWELS.map((v) => v.shape)) {
      const v = current[shape] ?? 0
      if (v > 0.02) shapes[shape] = v
    }
    out.push({ t: f.t, shapes })
  }
  return out
}
