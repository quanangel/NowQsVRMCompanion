// nowqs.screen — 截屏 / 屏幕贴图 / 识字 / 屏幕翻译 / 录屏 / 以图搜图 sidecar（NDJSON RPC，apiVersion 1）
// 数据：%APPDATA%\NowQsVRMCompanion\plugin-data\nowqs.screen\{data.json, shots\, recordings\, bin\}
// 截屏组件：cs\ScreenCap.cs 首次使用时经系统自带 csc.exe 编译为 bin\screencap.exe
// （WinForms 选区覆盖层 + GDI+ 捕获 + Windows 离线 OCR；物理像素坐标，DPI 感知；大图自动转 JPEG）。
// 截屏完成经宿主 open 主动贴窗口（autoPin），notify 仅气泡不进对话。
// 识字：OCR 结果存 shot.ocr 并开识字子页；屏幕翻译：OCR 后经宿主 translate 送入现有翻译链。
// 录屏：ffmpeg gdigrab 画面 + 声音来源（system=WASAPI loopback 混流 / mic=dshow / none），stdin 发 q 优雅停止。
// 以图搜图：百度 graph 直传；失败兜底复制图片到剪贴板并打开引擎页手动上传。
const readline = require('readline')
const fs = require('fs')
const path = require('path')
const os = require('os')
const { spawn, spawnSync } = require('child_process')

const DATA_DIR = path.join(
  process.env.APPDATA || path.join(os.homedir(), 'AppData', 'Roaming'),
  'NowQsVRMCompanion', 'plugin-data', 'nowqs.screen',
)
const SHOTS_DIR = path.join(DATA_DIR, 'shots')
const REC_DIR = path.join(DATA_DIR, 'recordings')
const BIN_DIR = path.join(DATA_DIR, 'bin')
const EXE = path.join(BIN_DIR, 'screencap.exe')
const CS_SRC = path.join(__dirname, 'cs', 'ScreenCap.cs')
const DATA_FILE = path.join(DATA_DIR, 'data.json')

// 贴图窗口边框/标题栏/工具条/内边距的估算高度宽度（与 ui/index.html 保持一致）
const CHROME_W = 48
const CHROME_H = 132
const MAX_SHOTS = 100
const MAX_RECORDINGS = 20
const MAX_REC_MS = 10 * 60 * 1000 // 单次录屏上限 10 分钟，防失控大文件

let config = {}
let state = { seq: 1, vseq: 1, shots: [], recordings: [], prefs: { panelTopmost: true, autoPin: true, recSource: 'system', autoAction: 'none', opacity: {}, size: {}, zoom: {} } }
let outSeq = 1
let busy = false
let activeChild = null
let rec = null // 进行中的录屏 {child,audioChild,id,file,w,h,mode,source,startedAt,timer,stopping,err,...}

const rl = readline.createInterface({ input: process.stdin, terminal: false })

function send(obj) { process.stdout.write(JSON.stringify(obj) + '\n') }
function log(m) { process.stderr.write(`[nowqs.screen] ${m}\n`) }

function load() {
  try {
    const s = JSON.parse(fs.readFileSync(DATA_FILE, 'utf8'))
    state = {
      seq: Number(s.seq) || 1,
      vseq: Number(s.vseq) || 1,
      shots: Array.isArray(s.shots) ? s.shots : [],
      recordings: Array.isArray(s.recordings) ? s.recordings : [],
      prefs: { panelTopmost: true, autoPin: true, recSource: 'system', autoAction: 'none', opacity: {}, size: {}, zoom: {}, ...(s.prefs && typeof s.prefs === 'object' ? s.prefs : {}) },
    }
  } catch { /* 首次运行 */ }
}

function save() {
  fs.mkdirSync(DATA_DIR, { recursive: true })
  const tmp = DATA_FILE + '.tmp'
  fs.writeFileSync(tmp, JSON.stringify(state, null, 2))
  fs.renameSync(tmp, DATA_FILE)
}

function now() { return Date.now() }
function pad(n) { return String(n).padStart(2, '0') }
function fmt(ms) {
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function clamp(v, lo, hi) { return Math.min(hi, Math.max(lo, v)) }

function parseArgs(text) {
  const t = String(text || '').trim()
  if (!t) return {}
  try {
    const v = JSON.parse(t)
    if (v && typeof v === 'object' && !Array.isArray(v)) return v
  } catch { /* 纯文本回退 */ }
  return { _raw: t }
}

function findShot(id) { return state.shots.find((x) => x.id === id) }
function shotPath(s) { return path.join(SHOTS_DIR, s.file) }
function findRec(id) { return state.recordings.find((x) => x.id === id) }
function recPath(r) { return path.join(REC_DIR, r.file) }
function cleanPrefs(id) {
  if (state.prefs.opacity) delete state.prefs.opacity[id]
  if (state.prefs.size) delete state.prefs.size[id]
  if (state.prefs.zoom) delete state.prefs.zoom[id]
}

// ---------- 截屏组件（C# → csc.exe 编译缓存） ----------

function ensureExe() {
  const srcMtime = fs.statSync(CS_SRC).mtimeMs
  try {
    if (fs.statSync(EXE).mtimeMs >= srcMtime) return EXE
  } catch { /* 未编译 */ }
  fs.mkdirSync(BIN_DIR, { recursive: true })
  const windir = process.env.WINDIR || 'C:\\Windows'
  const cscCandidates = [
    path.join(windir, 'Microsoft.NET', 'Framework64', 'v4.0.30319', 'csc.exe'),
    path.join(windir, 'Microsoft.NET', 'Framework', 'v4.0.30319', 'csc.exe'),
  ]
  const csc = cscCandidates.find((p) => fs.existsSync(p))
  if (!csc) throw new Error('未找到 .NET Framework csc.exe，无法编译截屏组件')
  // WinRT 引用：OCR 用 Completed 回调等待异步，无需 System.Runtime.WindowsRuntime；
  // 部分机器只有拆分 winmd（无统一 Windows.winmd），两种布局都兼容。
  const wm = path.join(windir, 'System32', 'WinMetadata')
  const refs = ['/r:System.Windows.Forms.dll', '/r:System.Drawing.dll', '/r:System.Runtime.dll']
  const split = ['Foundation', 'Storage', 'Graphics', 'Media', 'Globalization']
    .map((n) => path.join(wm, 'Windows.' + n + '.winmd'))
  if (split.every((p) => fs.existsSync(p))) {
    for (const p of split) refs.push('/r:' + p)
  } else {
    const unified = path.join(wm, 'Windows.winmd')
    if (!fs.existsSync(unified)) throw new Error('未找到 WinMetadata（Windows OCR 组件缺失）')
    refs.push('/r:' + unified)
  }
  const r = spawnSync(csc, [
    '/nologo', '/target:winexe', '/optimize+',
    '/out:' + EXE, ...refs, CS_SRC,
  ], { encoding: 'utf8', timeout: 60000, windowsHide: true })
  if (r.status !== 0 || !fs.existsSync(EXE)) {
    throw new Error('编译截屏组件失败：' + String(r.stdout || '') + String(r.stderr || ''))
  }
  log('screencap.exe 已编译')
  return EXE
}

// 运行截屏组件，解析 stdout 最后一行 JSON。timeoutMs=0 表示不限时（选区/另存对话框）。
function runExe(args, timeoutMs) {
  return new Promise((resolve, reject) => {
    const exe = ensureExe()
    const child = spawn(exe, args, { windowsHide: true })
    activeChild = child
    let out = ''
    let err = ''
    let killed = false
    let timer = null
    if (timeoutMs > 0) {
      timer = setTimeout(() => { killed = true; try { child.kill() } catch { /* 已退出 */ } }, timeoutMs)
    }
    child.stdout.on('data', (d) => { out += d })
    child.stderr.on('data', (d) => { err += d })
    child.on('error', (e) => {
      if (timer) clearTimeout(timer)
      activeChild = null
      reject(new Error('截屏组件启动失败：' + e.message))
    })
    child.on('close', (code) => {
      if (timer) clearTimeout(timer)
      activeChild = null
      if (killed) { reject(new Error('截屏超时')); return }
      const lines = out.split(/\r?\n/).filter((l) => l.trim())
      const last = lines[lines.length - 1] || ''
      let json = null
      try { json = JSON.parse(last) } catch { /* 非 JSON */ }
      if (!json) {
        reject(new Error(`截屏组件无输出（code=${code}）${err ? '：' + err.slice(0, 200) : ''}`))
        return
      }
      if (json.error) { reject(new Error(json.error)); return }
      resolve(json)
    })
  })
}

function toast(text) {
  send({ id: outSeq++, method: 'notify', params: { text, speak: false, chat: false } })
}

function pinSize(s) {
  const saved = (state.prefs.size || {})[s.id]
  if (Array.isArray(saved) && saved.length === 2) return { width: saved[0], height: saved[1] }
  const scale = s.scale || 1
  return {
    width: clamp(Math.round(s.w / scale) + CHROME_W, 260, 1600),
    height: clamp(Math.round(s.h / scale) + CHROME_H, 260, 1200),
  }
}

function openPin(s) {
  const sz = pinSize(s)
  send({
    id: outSeq++,
    method: 'open',
    params: { page: 'pin', kind: 'shot', id: s.id, title: `贴图 · ${s.id}（${s.w}×${s.h}）`, width: sz.width, height: sz.height },
  })
}

function openOcr(s) {
  send({
    id: outSeq++,
    method: 'open',
    params: { page: 'ocr', kind: 'shot', id: s.id, title: `识字 · ${s.id}`, width: 560, height: 480 },
  })
}

function sendTranslate(text) {
  send({ id: outSeq++, method: 'translate', params: { text } })
}

function openUrl(url) {
  // explorer 开 URL/文件夹不能带 windowsHide（CREATE_NO_WINDOW 会吞掉窗口，实测打不开）
  const child = spawn('explorer.exe', [url], { detached: true, stdio: 'ignore' })
  child.unref()
}

// ---------- 录屏（ffmpeg gdigrab 画面 + 声音来源 system/mic/none） ----------
// system=C# WASAPI loopback 抓系统播放声（原始 s16le PCM），停止后与画面 ffmpeg 混流 aac；
// mic=ffmpeg dshow 单进程直录；none=仅画面。画面/音频均 stdin 发 q 优雅停止；混流后删临时文件。
// 实测：WASAPI loopback 为端点音量后信号——系统静音时录到无声（audiostate 检测并气泡提示）。

const REC_SOURCES = ['system', 'mic', 'none']
const SOURCE_LABEL = { system: '系统声音', mic: '麦克风', none: '无声' }
function recSource() {
  const s = state.prefs.recSource
  return REC_SOURCES.indexOf(s) >= 0 ? s : 'system'
}
function sourceLabel(s) { return SOURCE_LABEL[s] || SOURCE_LABEL.none }

function stopRec() {
  if (!rec || rec.stopping) return
  rec.stopping = true
  if (rec.timer) clearTimeout(rec.timer)
  try { rec.child.stdin.write('q\n') } catch { /* 已退出 */ }
  if (rec.audioChild) { try { rec.audioChild.stdin.write('q\n') } catch { /* 已退出 */ } }
}

function registerRec(r) {
  state.recordings.unshift(r)
  while (state.recordings.length > MAX_RECORDINGS) {
    const old = state.recordings.pop()
    try { fs.unlinkSync(recPath(old)) } catch { /* 已不存在 */ }
  }
  save()
}

// dshow 音频采集设备名（麦克风）；本机无 Stereo Mix/loopback 设备，系统声音走 C# WASAPI。
function listMicDevices() {
  const r = spawnSync('ffmpeg', ['-hide_banner', '-list_devices', 'true', '-f', 'dshow', '-i', 'dummy'], { encoding: 'utf8', timeout: 10000, windowsHide: true })
  const out = String(r.stderr || '') + String(r.stdout || '')
  const names = []
  for (const line of out.split(/\r?\n/)) {
    const m = line.match(/"([^"]+)"\s*\(audio\)/)
    if (m) names.push(m[1])
  }
  return names
}

// 孤儿临时文件（崩溃/强杀残留）：启动时无进行中录屏，*.video.mp4 / *.pcm 可安全清
function cleanRecTemps() {
  try {
    for (const f of fs.readdirSync(REC_DIR)) {
      if (/\.(video\.mp4|pcm)$/.test(f)) { try { fs.unlinkSync(path.join(REC_DIR, f)) } catch { /* 占用 */ } }
    }
  } catch { /* 目录不存在 */ }
}

// 启动录屏：gdigrab 物理像素选区（offset 可负=副屏），libx264 ultrafast，宽高强制偶数。
// system 源画面先写临时 mp4，音频并行抓 PCM，双进程都结束后混流登记；mic/none 单进程直写。
function startRec(rect, mode) {
  const w = Math.max(2, rect.w & ~1) // yuv420p 要求偶数宽高
  const h = Math.max(2, rect.h & ~1)
  const id = 'v' + state.vseq++
  const file = id + '.mp4'
  fs.mkdirSync(REC_DIR, { recursive: true })
  const outPath = path.join(REC_DIR, file)
  let source = recSource()
  let micDevice = ''
  if (source === 'mic') {
    const devs = listMicDevices()
    if (!devs.length) {
      source = 'system'
      toast('未找到麦克风采集设备，已改用系统声音')
    } else micDevice = devs[0]
  }
  const videoArgs = [
    '-hide_banner', '-loglevel', 'error',
    '-f', 'gdigrab', '-framerate', '30',
    '-offset_x', String(rect.x), '-offset_y', String(rect.y),
    '-video_size', `${w}x${h}`, '-i', 'desktop',
  ]
  const encArgs = ['-c:v', 'libx264', '-preset', 'ultrafast', '-tune', 'zerolatency', '-pix_fmt', 'yuv420p', '-movflags', '+faststart']
  const mine = {
    id, file, w, h, mode, source, startedAt: now(), stopping: false, err: '',
    child: null, audioChild: null, audioInfo: null, audioErr: '', audioStartedAt: 0,
    tempVideo: source === 'system' ? path.join(REC_DIR, id + '.video.mp4') : null,
    tempPcm: source === 'system' ? path.join(REC_DIR, id + '.pcm') : null,
    videoDone: false, audioDone: source !== 'system', muxing: false,
  }
  const args = source === 'mic'
    ? videoArgs.concat(['-f', 'dshow', '-i', 'audio=' + micDevice], encArgs, ['-c:a', 'aac', '-b:a', '192k', outPath])
    : videoArgs.concat(encArgs, [mine.tempVideo || outPath])
  const child = spawn('ffmpeg', args, { windowsHide: true, stdio: ['pipe', 'ignore', 'pipe'] })
  mine.child = child
  rec = mine
  child.stderr.on('data', (d) => { mine.err += String(d) })
  child.on('error', (e) => {
    if (rec !== mine) return
    rec = null
    log('ffmpeg 启动失败：' + e.message)
    toast('录屏失败：未找到 ffmpeg，请安装并加入 PATH（' + e.message + '）')
  })
  child.on('close', () => {
    if (rec !== mine) return
    mine.videoDone = true
    finishRec(mine)
  })
  if (source === 'system') {
    startAudioCapture(mine)
    runExe(['audiostate'], 5000).then((m) => {
      if (rec === mine && m.mute) toast('系统输出当前静音，本次录屏声音将为无声')
    }).catch(() => { /* 检测失败不阻断录屏 */ })
  }
  mine.timer = setTimeout(() => {
    log('录屏达到 10 分钟上限，自动停止')
    stopRec()
  }, MAX_REC_MS)
  return { id, source }
}

// 系统声音：screencap recaudio → 原始 s16le PCM；首行 JSON 报 rate/channels；失败降级仅画面。
function startAudioCapture(mine) {
  let exe
  try { exe = ensureExe() } catch (e) {
    mine.audioDone = true
    log('截屏组件编译失败，仅录画面：' + e.message)
    toast('系统声音捕获不可用，仅录画面（' + e.message + '）')
    return
  }
  const a = spawn(exe, ['recaudio', mine.tempPcm], { windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'] })
  mine.audioChild = a
  mine.audioStartedAt = now()
  const arl = readline.createInterface({ input: a.stdout, terminal: false })
  arl.on('line', (line) => {
    let j = null
    try { j = JSON.parse(line) } catch { return }
    if (j && j.ok && j.rate && !j.stopped) mine.audioInfo = { rate: Number(j.rate), channels: Number(j.channels) || 2 }
    if (j && j.error) {
      mine.audioErr = String(j.error)
      log('系统声音捕获失败：' + j.error)
      toast('系统声音捕获失败，仅录画面（' + j.error + '）')
    }
  })
  a.stderr.on('data', (d) => { mine.audioErr += String(d) })
  a.on('error', (e) => {
    mine.audioErr = e.message
    mine.audioDone = true
    log('系统声音组件启动失败：' + e.message)
    toast('系统声音捕获不可用，仅录画面')
    finishRec(mine)
  })
  a.on('close', () => {
    mine.audioDone = true
    finishRec(mine)
  })
}

// 画面/音频双结束后：system 混流（视频 copy + PCM→aac，itsoffset 补偿音频启动延迟）再登记；
// 混流/音频失败降级仅画面（临时 mp4 改名），mic/none 直接登记。
function finishRec(mine) {
  if (rec !== mine || !mine.videoDone || !mine.audioDone || mine.muxing) return
  const outPath = path.join(REC_DIR, mine.file)
  const videoPath = mine.tempVideo || outPath
  let bytes = 0
  try { bytes = fs.statSync(videoPath).size } catch { /* 未生成 */ }
  const dropTemps = () => {
    for (const p of [mine.tempVideo, mine.tempPcm]) { if (p) { try { fs.unlinkSync(p) } catch { /* 已不存在 */ } } }
  }
  const register = (audio, size) => {
    const r = { id: mine.id, file: mine.file, w: mine.w, h: mine.h, mode: mine.mode, audio, createdAt: mine.startedAt, durationMs: now() - mine.startedAt, bytes: size }
    registerRec(r)
    toast(`🎬 录屏已保存 ${mine.id}（${(r.durationMs / 1000).toFixed(1)}s，${mine.w}×${mine.h}，${sourceLabel(audio)}）`)
  }
  if (bytes <= 1000) {
    rec = null
    dropTemps()
    toast('录屏失败：' + (mine.err.trim().slice(-200) || '未生成视频文件'))
    return
  }
  let pcmBytes = 0
  if (mine.tempPcm) { try { pcmBytes = fs.statSync(mine.tempPcm).size } catch { /* 无 */ } }
  if (!mine.audioInfo || pcmBytes <= 0) {
    rec = null
    if (mine.tempVideo) { try { fs.renameSync(mine.tempVideo, outPath) } catch { /* 已不存在 */ } }
    dropTemps()
    register(mine.source === 'mic' ? 'mic' : 'none', bytes)
    return
  }
  mine.muxing = true
  const offset = clamp((mine.audioStartedAt - mine.startedAt) / 1000, 0, 2).toFixed(3)
  const mux = spawn('ffmpeg', [
    '-hide_banner', '-loglevel', 'error',
    '-i', videoPath,
    '-f', 's16le', '-ar', String(mine.audioInfo.rate), '-ac', String(mine.audioInfo.channels),
    '-itsoffset', offset, '-i', mine.tempPcm,
    '-c:v', 'copy', '-c:a', 'aac', '-b:a', '192k', outPath,
  ], { windowsHide: true, stdio: ['ignore', 'ignore', 'pipe'] })
  let muxErr = ''
  mux.stderr.on('data', (d) => { muxErr += String(d) })
  mux.on('error', (e) => { muxErr = e.message })
  mux.on('close', () => {
    if (rec !== mine) return
    rec = null
    let outBytes = 0
    try { outBytes = fs.statSync(outPath).size } catch { /* 未生成 */ }
    let audio = 'system'
    if (outBytes <= 1000) {
      audio = 'none'
      try { fs.renameSync(videoPath, outPath) } catch { /* 已不存在 */ }
      log('混流失败，保留仅画面：' + muxErr.slice(-200))
      toast('声音混流失败，已保留仅画面录屏')
    }
    dropTemps()
    register(audio, outBytes > 1000 ? outBytes : bytes)
  })
}

// 录屏选区流程：与 captureFlow 类似但不截屏——select 只返回矩形，bounds 取光标所在屏。
function recordFlow(mode) {
  if (rec) throw new Error('已有录屏正在进行，请先「停止」')
  if (busy) throw new Error('已有截屏/选区正在进行，请先完成或取消（Esc）')
  busy = true
  if (mode === 'full') {
    return runExe(['bounds'], 5000).then((m) => {
      busy = false
      const r = startRec(m, 'full')
      return `录屏已开始 ${r.id}（${m.w}×${m.h}，${sourceLabel(r.source)}），点「停止」结束`
    }).catch((e) => { busy = false; throw e })
  }
  runExe(['select'], 0).then((m) => {
    busy = false
    if (m.cancel) return
    startRec(m, 'region')
  }).catch((e) => {
    busy = false
    log('录屏选区失败：' + e.message)
    toast('录屏失败：' + e.message)
  })
  return '选区覆盖层已启动：拖拽选择要录屏的区域，Esc 或右键取消'
}

// ---------- 以图搜图（百度 graph 直传，失败兜底复制+引擎页） ----------
// 实测 2026-11：graph.baidu.com/upload 对非浏览器客户端一律 {"status":1,"msg":"Reject"}
// （含完整表单字段/cookie/wise 端点/1x1 图），直传保留尝试，兜底复制+引擎页为实际主路径。

async function searchShot(s) {
  const buf = fs.readFileSync(shotPath(s))
  const mime = s.fmt === 'jpeg' ? 'image/jpeg' : 'image/png'
  try {
    const fd = new FormData()
    fd.append('image', new Blob([buf], { type: mime }), s.file)
    const r = await fetch('https://graph.baidu.com/upload?uptime=' + now(), {
      method: 'POST', body: fd, signal: AbortSignal.timeout(20000),
    })
    const j = await r.json()
    const url = j && j.data && j.data.url
    if (!r.ok || !url) throw new Error('百度识图返回异常（status=' + r.status + '）')
    openUrl(url)
    toast(`🔍 已打开百度识图结果（${s.id}）`)
    return `已上传 ${s.id} 并打开百度识图结果页`
  } catch (e) {
    log('百度识图上传失败：' + e.message)
    // 兜底：图片进剪贴板 + 打开引擎页，用户可手动粘贴/上传
    let copied = false
    try {
      const m = await runExe(['copy', shotPath(s)], 10000)
      copied = !!m.ok
    } catch { /* 剪贴板失败仍开引擎页 */ }
    openUrl('https://graph.baidu.com')
    toast('识图上传失败，已打开百度识图' + (copied ? '并复制图片，可粘贴上传' : '，可手动上传图片'))
    return `上传失败（${e.message}）；已打开百度识图引擎页` + (copied ? '，图片已复制到剪贴板，可粘贴上传' : '')
  }
}

function registerShot(m) {
  const id = 's' + state.seq++
  const s = {
    id, x: m.x, y: m.y, w: m.w, h: m.h,
    scale: Number(m.scale) || 1, fmt: m.fmt || 'png',
    file: path.basename(m.path), bytes: Number(m.bytes) || 0, createdAt: now(),
  }
  state.shots.unshift(s)
  while (state.shots.length > MAX_SHOTS) {
    const old = state.shots.pop()
    try { fs.unlinkSync(shotPath(old)) } catch { /* 已不存在 */ }
    cleanPrefs(old.id)
  }
  save()
  return s
}

function afterCapture(m) {
  const s = registerShot(m)
  if (state.prefs.autoPin !== false) openPin(s)
  toast(`📸 已截屏 ${s.id}（${s.w}×${s.h}）`)
  return s
}

// eSearch 式「框选后立马执行操作」：区域截屏确认后按偏好自动 识字/翻译/复制/贴图（异步，失败仅气泡）
const AUTO_ACTIONS = ['none', 'ocr', 'translate', 'copy', 'pin']
function runAutoAction(s) {
  const act = state.prefs.autoAction || 'none'
  if (act === 'ocr') {
    ocrShot(s).catch((e) => { log('自动识字失败：' + e.message); toast('自动识字失败：' + e.message) })
  } else if (act === 'translate') {
    ocrShot(s, { open: false }).then((r) => {
      sendTranslate(r.text)
      toast(`🌐 ${s.id} 已识别 ${r.text.length} 字并送入翻译窗口`)
    }).catch((e) => { log('自动翻译失败：' + e.message); toast('自动翻译失败：' + e.message) })
  } else if (act === 'copy') {
    runExe(['copy', shotPath(s)], 10000).then((m) => {
      if (m.ok) toast(`📋 已复制截屏 ${s.id} 到剪贴板`)
    }).catch(() => { /* 剪贴板占用忽略 */ })
  } else if (act === 'pin') {
    if (state.prefs.autoPin === false) openPin(s)
  }
}

// OCR 识别（4K 整屏实测约 1s，25s 超时留足余量）；结果存 shot.ocr，默认开识字子页。
function ocrShot(s, opts) {
  const open = !opts || opts.open !== false
  return runExe(['ocr', shotPath(s)], 25000).then((m) => {
    const text = String(m.text || '').trim()
    if (!text) throw new Error('未识别到文字（试试更清晰、文字更大的区域）')
    s.ocr = { text, lang: m.lang || '', at: now() }
    save()
    if (open) openOcr(s)
    toast(`🔤 ${s.id} 识别 ${text.length} 字`)
    return s.ocr
  })
}

function parseMode(a) {
  const mode = String(a.mode || a._raw || 'region').trim().toLowerCase()
  if (mode !== 'region' && mode !== 'full' && mode !== 'scroll') throw new Error('mode 仅支持 region（选区）/ full（光标所在屏全屏）/ scroll（竖向滚动拼接）')
  return mode
}

// 捕获流程（busy 防并发）：full 同步等结果；region 覆盖层由用户操作，立即返回，
// 完成后调 after(m)（可返回 Promise）。after 里自行决定贴图/识字/翻译。
function captureFlow(mode, after, verb, annotate, dir) {
  if (busy) throw new Error('已有截屏正在进行，请先完成或取消（Esc）')
  fs.mkdirSync(SHOTS_DIR, { recursive: true })
  const outPath = path.join(SHOTS_DIR, 's' + state.seq + '.png')
  busy = true
  if (mode === 'full') {
    return runExe(['capture', 'full', outPath], 20000).then((m) => {
      busy = false
      if (m.cancel) return '已取消截屏'
      return after(m)
    }).catch((e) => { busy = false; throw e })
  }
  const args = mode === 'scroll' ? ['capture', 'scroll', outPath, dir || 'v'] : ['capture', 'region', outPath]
  if (annotate && mode !== 'scroll') args.push('annotate')
  runExe(args, 0).then((m) => {
    busy = false
    if (m.cancel) return
    return after(m)
  }).catch((e) => {
    busy = false
    log('选区截屏失败：' + e.message)
    toast('截屏失败：' + e.message)
  })
  if (mode === 'scroll') return '滚动截屏已启动：拖拽选择要拼接的区域，松开后自动' + (dir === 'h' ? '向右' : dir === 'd' ? '蛇形（竖横交替）' : '向下') + '滚动并逐帧拼接（滚完自动停止，上限 60 帧），Esc 或右键取消选区'
  if (annotate) return '选区覆盖层已启动：拖拽选区后进入标注（移动/矩形/椭圆/箭头/画笔/文字/马赛克/取色器/模糊，8 色 3 线宽、圆角/羽化弹层；Ctrl+Z 撤销、方向键微调选区、F2 四则运算精调 X/Y/W/H；未选区时放大镜看色/坐标、单击复制色值），回车确认（移动工具下双击亦可），Esc/右键取消'
  return `选区覆盖层已启动：拖拽选择要${verb || '截屏'}的区域，Esc 或右键取消`
}

// ---------- 命令 ----------

const handlers = {
  screen_capture(a) {
    const mode = parseMode(a)
    return captureFlow(mode, (m) => {
      const s = afterCapture(m)
      if (mode === 'region' || mode === 'scroll') runAutoAction(s)
      return `已截屏 ${s.id}（${s.w}×${s.h}）`
    }, null, true, mode === 'scroll' ? String((a && a.dir) || 'v') : undefined)
  },

  // 滚动拼接（eSearch 清单第④批）：选区松开后自动滚动逐帧拼接，到底自动停；dir=v 竖/h 横/d 对角
  screen_scroll(a) {
    const dir = String((a && a.dir) || 'v').trim().toLowerCase()
    if (dir !== 'v' && dir !== 'h' && dir !== 'd') throw new Error('dir 仅支持 v（竖向）/ h（横向）/ d（对角）')
    return captureFlow('scroll', (m) => {
      const s = afterCapture(m)
      runAutoAction(s)
      return `已滚动截屏 ${s.id}（${s.w}×${s.h}）`
    }, '滚动拼接', false, dir)
  },

  // 识字：Windows 离线 OCR。传 id 识别已有截屏；否则先截屏（默认选区）再识别。
  // 结果存 shot.ocr 并开识字子页（复制/翻译/贴图），不走 autoPin。
  screen_ocr(a) {
    const id = String(a.id || '').trim()
    if (id) {
      const s = findShot(id)
      if (!s) throw new Error(`截屏不存在：${id}`)
      return ocrShot(s).then((r) => r.text)
    }
    return captureFlow(parseMode(a), (m) => {
      const s = registerShot(m)
      return ocrShot(s).then((r) => r.text)
    }, '识别')
  },

  // 屏幕翻译：OCR 后经宿主 translate 送入现有翻译窗口（LLM 翻译链，遵循仅本地锁）。
  // 传 text 直接翻译；传 id 用已有截屏（有缓存 OCR 则复用）；否则先截屏再识别。
  screen_translate(a) {
    const direct = String(a.text || '').trim()
    if (direct) {
      sendTranslate(direct)
      return `已送入翻译窗口（${direct.length} 字）`
    }
    const id = String(a.id || '').trim()
    if (id) {
      const s = findShot(id)
      if (!s) throw new Error(`截屏不存在：${id}`)
      const p = s.ocr && s.ocr.text ? Promise.resolve(s.ocr) : ocrShot(s, { open: false })
      return p.then((r) => {
        sendTranslate(r.text)
        return `已识别 ${r.text.length} 字并送入翻译窗口`
      })
    }
    return captureFlow(parseMode(a), (m) => {
      const s = registerShot(m)
      return ocrShot(s, { open: false }).then((r) => {
        sendTranslate(r.text)
        return `已识别 ${r.text.length} 字并送入翻译窗口`
      })
    }, '翻译')
  },

  // 复制识别文本到剪贴板：传 text 直接复制；传 id 复制该截屏的 OCR 结果。
  screen_copytext(a) {
    let text = String(a.text || '')
    if (!text.trim()) {
      const s = findShot(String(a.id || a._raw || ''))
      if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
      if (!s.ocr || !s.ocr.text) throw new Error('该截屏尚未识别文字，请先「识字」')
      text = s.ocr.text
    }
    const tmp = path.join(DATA_DIR, 'copytext.tmp')
    fs.writeFileSync(tmp, text, 'utf8')
    return runExe(['copytext', tmp], 10000).then((m) => {
      try { fs.unlinkSync(tmp) } catch { /* 已不存在 */ }
      if (m.ok) return `已复制 ${text.length} 字到剪贴板`
      throw new Error('复制失败')
    })
  },

  screen_list(a) {
    const q = String(a.query || a._raw || '').trim().toLowerCase()
    const list = state.shots.filter((s) => !q || s.id.toLowerCase().includes(q))
    if (!list.length) return q ? `没有匹配「${q}」的截屏` : '暂无截屏'
    return `截屏 ${list.length} 张：\n` + list.map((s) => `${s.id} | ${s.w}×${s.h} | ${fmt(s.createdAt)} | ${s.fmt}`).join('\n')
  },

  // 面板/贴图窗口使用：返回图片 base64（可能很大，LLM 慎用）
  screen_get(a) {
    const s = findShot(String(a.id || a._raw || ''))
    if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
    const data = fs.readFileSync(shotPath(s)).toString('base64')
    return JSON.stringify({ id: s.id, w: s.w, h: s.h, scale: s.scale, fmt: s.fmt, createdAt: s.createdAt, data })
  },

  screen_pin(a) {
    const s = findShot(String(a.id || a._raw || ''))
    if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
    openPin(s)
    return `已打开贴图窗口 ${s.id}（${s.w}×${s.h}）`
  },

  screen_copy(a) {
    const s = findShot(String(a.id || a._raw || ''))
    if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
    return runExe(['copy', shotPath(s)], 10000).then((m) => {
      if (m.ok) return `已复制截屏 ${s.id} 到剪贴板`
      throw new Error('复制失败')
    })
  },

  screen_saveas(a) {
    const s = findShot(String(a.id || a._raw || ''))
    if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
    return runExe(['saveas', shotPath(s)], 0).then((m) => {
      if (m.cancel) return '已取消另存'
      return `已另存为 ${m.path}`
    })
  },

  screen_delete(a) {
    const id = String(a.id || a._raw || '')
    const i = state.shots.findIndex((x) => x.id === id)
    if (i < 0) throw new Error(`截屏不存在：${id}`)
    const [s] = state.shots.splice(i, 1)
    try { fs.unlinkSync(shotPath(s)) } catch { /* 已不存在 */ }
    cleanPrefs(s.id)
    save()
    return `已删除截屏 ${s.id}`
  },

  screen_folder(a) {
    const id = String(a.id || a._raw || '').trim()
    if (id.startsWith('v')) {
      fs.mkdirSync(REC_DIR, { recursive: true })
      const r = findRec(id)
      if (!r) throw new Error(`录屏不存在：${id}`)
      const child = spawn('explorer.exe', ['/select,', recPath(r)], { detached: true, stdio: 'ignore' })
      child.unref()
      return `已在资源管理器中定位 ${r.id}`
    }
    fs.mkdirSync(SHOTS_DIR, { recursive: true })
    const s = id ? findShot(id) : null
    const args = s ? ['/select,', shotPath(s)] : [SHOTS_DIR]
    const child = spawn('explorer.exe', args, { detached: true, stdio: 'ignore' })
    child.unref()
    return s ? `已在资源管理器中定位 ${s.id}` : '已打开截屏文件夹'
  },

  // 录屏：ffmpeg gdigrab 画面 + 声音（recSource：system/mic/none）。region 选区异步立即返回；full 光标所在屏。
  screen_record(a) {
    return recordFlow(parseMode(a))
  },

  screen_record_stop() {
    if (!rec) throw new Error('当前没有进行中的录屏')
    stopRec()
    return '正在停止录屏，完成后气泡通知并登记到列表'
  },

  // 录屏开关（快捷键动作）：进行中=停止，否则全屏开始（声音来源随面板偏好 recSource）
  screen_record_toggle() {
    if (rec) {
      if (!rec.stopping) stopRec()
      return '正在停止录屏，完成后气泡通知并登记到列表'
    }
    return recordFlow('full')
  },

  screen_record_play(a) {
    const r = findRec(String(a.id || a._raw || ''))
    if (!r) throw new Error(`录屏不存在：${a.id || a._raw}`)
    openUrl(recPath(r))
    return `已用默认播放器打开 ${r.id}`
  },

  screen_record_delete(a) {
    const id = String(a.id || a._raw || '')
    const i = state.recordings.findIndex((x) => x.id === id)
    if (i < 0) throw new Error(`录屏不存在：${id}`)
    const [r] = state.recordings.splice(i, 1)
    try { fs.unlinkSync(recPath(r)) } catch { /* 已不存在 */ }
    for (const suffix of ['.video.mp4', '.pcm']) {
      try { fs.unlinkSync(path.join(REC_DIR, r.id + suffix)) } catch { /* 已不存在 */ }
    }
    save()
    return `已删除录屏 ${r.id}`
  },

  // 以图搜图：百度 graph 直传开结果页；失败兜底复制图片+打开引擎页。
  screen_search(a) {
    const s = findShot(String(a.id || a._raw || ''))
    if (!s) throw new Error(`截屏不存在：${a.id || a._raw}`)
    return searchShot(s)
  },

  // 面板偏好（置顶、自动贴图、贴图窗可见度/尺寸/缩放），面板 UI 使用；随 screen_board 下发
  screen_prefs(a) {
    if (a.panelTopmost !== undefined) state.prefs.panelTopmost = !!a.panelTopmost
    if (a.autoPin !== undefined) state.prefs.autoPin = !!a.autoPin
    if (a.recSource !== undefined) {
      const s = String(a.recSource)
      if (REC_SOURCES.indexOf(s) >= 0) state.prefs.recSource = s
    }
    if (a.autoAction !== undefined) {
      const s = String(a.autoAction)
      if (AUTO_ACTIONS.indexOf(s) >= 0) state.prefs.autoAction = s
    }
    if (a.opacity && typeof a.opacity === 'object') {
      if (!state.prefs.opacity) state.prefs.opacity = {}
      for (const [id, v] of Object.entries(a.opacity)) {
        const n = Math.round(Number(v))
        if (!id || !Number.isFinite(n)) continue
        state.prefs.opacity[id] = clamp(n, 20, 100)
      }
    }
    if (a.size && typeof a.size === 'object') {
      if (!state.prefs.size) state.prefs.size = {}
      for (const [id, wh] of Object.entries(a.size)) {
        if (!id || !Array.isArray(wh) || wh.length !== 2) continue
        const w = Math.round(Number(wh[0]))
        const h = Math.round(Number(wh[1]))
        if (!Number.isFinite(w) || !Number.isFinite(h)) continue
        state.prefs.size[id] = [clamp(w, 260, 1600), clamp(h, 260, 1200)]
      }
    }
    if (a.zoom && typeof a.zoom === 'object') {
      if (!state.prefs.zoom) state.prefs.zoom = {}
      for (const [id, v] of Object.entries(a.zoom)) {
        const n = Number(v)
        if (!id || !Number.isFinite(n)) continue
        state.prefs.zoom[id] = Math.round(clamp(n, 0.1, 8) * 100) / 100
      }
    }
    save()
    return '已保存面板偏好'
  },

  screen_board() {
    return JSON.stringify({
      ...state,
      recording: rec ? { id: rec.id, w: rec.w, h: rec.h, mode: rec.mode, source: rec.source, startedAt: rec.startedAt, stopping: rec.stopping } : null,
    })
  },
}

// ---------- RPC ----------

rl.on('line', (line) => {
  let msg
  try { msg = JSON.parse(line) } catch { return }
  if (!msg || typeof msg.id !== 'number' || !msg.method) return

  if (msg.method === 'initialize') {
    config = (msg.params && msg.params.config) || {}
    load()
    fs.mkdirSync(SHOTS_DIR, { recursive: true })
    cleanRecTemps()
    send({ id: msg.id, result: { ok: true } })
    return
  }

  if (msg.method === 'command.invoke') {
    const name = msg.params && msg.params.name
    const text = (msg.params && msg.params.args && msg.params.args.text) || ''
    const fn = handlers[name]
    if (!fn) { send({ id: msg.id, error: `未知命令：${name}` }); return }
    try {
      const r = fn(parseArgs(text))
      if (r && typeof r.then === 'function') {
        r.then((text2) => send({ id: msg.id, result: { text: String(text2), speak: false } }))
          .catch((e) => send({ id: msg.id, error: String(e && e.message ? e.message : e) }))
      } else {
        send({ id: msg.id, result: { text: String(r), speak: false } })
      }
    } catch (e) {
      send({ id: msg.id, error: String(e && e.message ? e.message : e) })
    }
    return
  }

  if (msg.method === 'event') {
    send({ id: msg.id, result: { ok: true } })
    return
  }

  send({ id: msg.id, error: `未知方法：${msg.method}` })
})

process.on('SIGTERM', () => {
  if (rec) {
    try { rec.child.stdin.write('q\n') } catch { /* 已退出 */ }
    if (rec.audioChild) { try { rec.audioChild.stdin.write('q\n') } catch { /* 已退出 */ } }
  }
  if (activeChild) { try { activeChild.kill() } catch { /* 已退出 */ } }
  process.exit(0)
})
process.on('disconnect', () => process.exit(0))
// 宿主崩溃/强杀时 stdin EOF：与 SIGTERM 同样优雅停录屏后退出，避免孤儿进程
rl.on('close', () => {
  if (rec) {
    try { rec.child.stdin.write('q\n') } catch { /* 已退出 */ }
    if (rec.audioChild) { try { rec.audioChild.stdin.write('q\n') } catch { /* 已退出 */ } }
  }
  process.exit(0)
})