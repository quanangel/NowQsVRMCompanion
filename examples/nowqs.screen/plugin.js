// nowqs.screen — 截屏 / 屏幕贴图 / 识字 / 屏幕翻译 sidecar（NDJSON RPC，apiVersion 1）
// 数据：%APPDATA%\NowQsVRMCompanion\plugin-data\nowqs.screen\{data.json, shots\, bin\}
// 截屏组件：cs\ScreenCap.cs 首次使用时经系统自带 csc.exe 编译为 bin\screencap.exe
// （WinForms 选区覆盖层 + GDI+ 捕获 + Windows 离线 OCR；物理像素坐标，DPI 感知；大图自动转 JPEG）。
// 截屏完成经宿主 open 主动贴窗口（autoPin），notify 仅气泡不进对话。
// 识字：OCR 结果存 shot.ocr 并开识字子页；屏幕翻译：OCR 后经宿主 translate 送入现有翻译链。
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
const BIN_DIR = path.join(DATA_DIR, 'bin')
const EXE = path.join(BIN_DIR, 'screencap.exe')
const CS_SRC = path.join(__dirname, 'cs', 'ScreenCap.cs')
const DATA_FILE = path.join(DATA_DIR, 'data.json')

// 贴图窗口边框/标题栏/工具条/内边距的估算高度宽度（与 ui/index.html 保持一致）
const CHROME_W = 48
const CHROME_H = 132
const MAX_SHOTS = 100

let config = {}
let state = { seq: 1, shots: [], prefs: { panelTopmost: true, autoPin: true, opacity: {}, size: {}, zoom: {} } }
let outSeq = 1
let busy = false
let activeChild = null

const rl = readline.createInterface({ input: process.stdin, terminal: false })

function send(obj) { process.stdout.write(JSON.stringify(obj) + '\n') }
function log(m) { process.stderr.write(`[nowqs.screen] ${m}\n`) }

function load() {
  try {
    const s = JSON.parse(fs.readFileSync(DATA_FILE, 'utf8'))
    state = {
      seq: Number(s.seq) || 1,
      shots: Array.isArray(s.shots) ? s.shots : [],
      prefs: { panelTopmost: true, autoPin: true, opacity: {}, size: {}, zoom: {}, ...(s.prefs && typeof s.prefs === 'object' ? s.prefs : {}) },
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
  if (mode !== 'region' && mode !== 'full') throw new Error('mode 仅支持 region（选区）或 full（光标所在屏全屏）')
  return mode
}

// 捕获流程（busy 防并发）：full 同步等结果；region 覆盖层由用户操作，立即返回，
// 完成后调 after(m)（可返回 Promise）。after 里自行决定贴图/识字/翻译。
function captureFlow(mode, after, verb) {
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
  runExe(['capture', 'region', outPath], 0).then((m) => {
    busy = false
    if (m.cancel) return
    return after(m)
  }).catch((e) => {
    busy = false
    log('选区截屏失败：' + e.message)
    toast('截屏失败：' + e.message)
  })
  return `选区覆盖层已启动：拖拽选择要${verb || '截屏'}的区域，Esc 或右键取消`
}

// ---------- 命令 ----------

const handlers = {
  screen_capture(a) {
    return captureFlow(parseMode(a), (m) => {
      const s = afterCapture(m)
      return `已截屏 ${s.id}（${s.w}×${s.h}）`
    })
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
    fs.mkdirSync(SHOTS_DIR, { recursive: true })
    const id = String(a.id || a._raw || '').trim()
    const s = id ? findShot(id) : null
    const args = s ? ['/select,', shotPath(s)] : [SHOTS_DIR]
    const child = spawn('explorer.exe', args, { detached: true, stdio: 'ignore', windowsHide: true })
    child.unref()
    return s ? `已在资源管理器中定位 ${s.id}` : '已打开截屏文件夹'
  },

  // 面板偏好（置顶、自动贴图、贴图窗可见度/尺寸/缩放），面板 UI 使用；随 screen_board 下发
  screen_prefs(a) {
    if (a.panelTopmost !== undefined) state.prefs.panelTopmost = !!a.panelTopmost
    if (a.autoPin !== undefined) state.prefs.autoPin = !!a.autoPin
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

  screen_board() { return JSON.stringify(state) },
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
  if (activeChild) { try { activeChild.kill() } catch { /* 已退出 */ } }
  process.exit(0)
})
process.on('disconnect', () => process.exit(0))