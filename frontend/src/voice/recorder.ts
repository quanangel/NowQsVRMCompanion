export interface Recording {
  base64: string
  mime: string
}

interface Session {
  rec: MediaRecorder
  stream: MediaStream
  chunks: Blob[]
  done: Promise<Recording | null>
  resolve: (r: Recording | null) => void
  timer: number
  settled: boolean
  mime: string
}

let active: Session | null = null
let startGen = 0 // 代数：gUM await 期间的 cancel/新 start 使旧 pending start 失效，免漏停麦克风孤儿会话

export function isRecording(): boolean {
  return active !== null
}

export interface RecordingSession {
  done: Promise<Recording | null>
}

/**
 * 开始录音。返回的 session.done 在停止录音（手动 stopRecording、达到 maxMs 或取消）后解析：
 * 成功得到音频，取消/无数据为 null。
 */
export async function startRecording(maxMs = 60000): Promise<RecordingSession> {
  cancelRecording()
  const gen = ++startGen

  const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
  if (gen !== startGen) {
    // 等待麦克风期间已被取消/新一轮取代：释放刚拿到的流，避免麦克风长热
    stream.getTracks().forEach((t) => t.stop())
    return { done: Promise.resolve(null) }
  }
  const mime = MediaRecorder.isTypeSupported('audio/webm;codecs=opus')
    ? 'audio/webm;codecs=opus'
    : 'audio/webm'
  const rec = new MediaRecorder(stream, { mimeType: mime })

  let resolveFn: (r: Recording | null) => void = () => {}
  const done = new Promise<Recording | null>((resolve) => {
    resolveFn = resolve
  })

  const s: Session = {
    rec,
    stream,
    chunks: [],
    done,
    resolve: resolveFn,
    timer: 0,
    settled: false,
    mime,
  }
  active = s

  rec.ondataavailable = (e) => {
    if (e.data && e.data.size > 0) s.chunks.push(e.data)
  }
  rec.onstop = () => finalize(s)

  s.timer = window.setTimeout(() => {
    stopRecording()
  }, maxMs)
  rec.start(250)
  return { done }
}

function finalize(s: Session) {
  if (s.settled) return
  s.settled = true
  window.clearTimeout(s.timer)
  s.stream.getTracks().forEach((t) => t.stop())
  if (active === s) active = null

  if (s.chunks.length === 0) {
    s.resolve(null)
    return
  }
  const blob = new Blob(s.chunks, { type: s.mime })
  void blob
    .arrayBuffer()
    .then((buf) => {
      const bytes = new Uint8Array(buf)
      let bin = ''
      const step = 0x8000
      for (let i = 0; i < bytes.length; i += step) {
        bin += String.fromCharCode(...bytes.subarray(i, i + step))
      }
      s.resolve({ base64: btoa(bin), mime: s.mime })
    })
    .catch(() => s.resolve(null))
}

/** 结束录音（数据通过 startRecording 返回的 Promise 取得）。 */
export function stopRecording(): void {
  const s = active
  if (!s) return
  try {
    s.rec.stop()
  } catch {
    finalize(s)
  }
}

/** 放弃本次录音（Promise 解析为 null）。 */
export function cancelRecording(): void {
  startGen++ // 使 gUM 等待中的 pending start 失效
  const s = active
  if (!s) return
  s.settled = true
  window.clearTimeout(s.timer)
  try {
    s.rec.stop()
  } catch {
    /* ignore */
  }
  s.stream.getTracks().forEach((t) => t.stop())
  s.resolve(null)
  active = null
}