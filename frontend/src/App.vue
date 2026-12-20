<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Events, Screens } from '@wailsio/runtime'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as LLMService from '../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as ShortcutService from '../bindings/nowqsvrmcompanion/internal/shortcut/shortcutservice'
import * as ClipboardService from '../bindings/nowqsvrmcompanion/internal/clipboard/clipboardservice'
import { store } from './stores/app'
import { pushMessage } from './stores/app'
import { VRMStage } from './three/VRMStage'
import { setStage } from './three/current'
import { playWav, stopPlayback } from './voice/player'
import Toolbar from './ui/Toolbar.vue'
import ChatBubble from './ui/ChatBubble.vue'
import { t } from './i18n'
import { HIT_CELL, bytesToBase64, dilateInto, gridSize, maskBytes, setMaskBit } from './hitMask'

const WIN_W = 400
const WIN_H = 640

const canvasEl = ref<HTMLCanvasElement | null>(null)
let stage: VRMStage | null = null
let removeMouse: (() => void) | null = null
let loadedName = ''
let avatarSeq = 0
const unsubs: Array<() => void> = []

let downX = 0
let downY = 0
let gazeSeen = false
let maskTimer = 0
let lastMaskKey = ''

// 主窗交互掩码：模型可见像素（外扩 1 格）+ 工具按钮/气泡/提示等可见 DOM 控件。
// 透明区域交给宿主按平台原生方式穿透；未上报前宿主保持整窗可交互。
function buildHitMask() {
  const { cols, rows } = gridSize(window.innerWidth || WIN_W, window.innerHeight || WIN_H)
  const bits = new Uint8Array(maskBytes(cols, rows))
  const model = stage?.getHitMask()
  if (model && model.cols === cols && model.rows === rows) {
    dilateInto(bits, cols, rows, model.bits, 1)
  }
  const controls = document.querySelectorAll('.toolbar .tool-btn, .bubble, .toast')
  controls.forEach((el) => {
    const r = el.getBoundingClientRect()
    if (r.width <= 0 || r.height <= 0) return
    const x0 = Math.max(0, Math.floor((r.left - 1) / HIT_CELL))
    const y0 = Math.max(0, Math.floor((r.top - 1) / HIT_CELL))
    const x1 = Math.min(cols - 1, Math.ceil((r.right + 1) / HIT_CELL) - 1)
    const y1 = Math.min(rows - 1, Math.ceil((r.bottom + 1) / HIT_CELL) - 1)
    for (let y = y0; y <= y1; y++) {
      for (let x = x0; x <= x1; x++) setMaskBit(bits, cols, x, y)
    }
  })
  return { cols, rows, bits }
}

async function pushHitMask() {
  const { cols, rows, bits } = buildHitMask()
  const data = bytesToBase64(bits)
  const key = `${cols}x${rows}:${data}`
  if (key === lastMaskKey) return
  try {
    await WindowService.SetMainHitMask(cols, rows, data)
    lastMaskKey = key
  } catch {
    /* 宿主暂不可用：下一轮重试 */
  }
}

function onCanvasPointerDown(e: PointerEvent) {
  downX = e.screenX
  downY = e.screenY
}

function onCanvasPointerUp(e: PointerEvent) {
  if (Math.hypot(e.screenX - downX, e.screenY - downY) < 5) {
    stage?.react()
  }
}

function base64ToArrayBuffer(b64: string): ArrayBuffer {
  const bin = atob(b64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return bytes.buffer
}

async function loadAvatar(name: string) {
  if (!stage || !name) return
  if (name === loadedName && stage.hasModel()) return
  const seq = ++avatarSeq // 快速切换 A→B：旧加载后到不得覆盖/处置新模型
  try {
    const b64 = await ConfigService.ReadAvatarModel(name)
    if (seq !== avatarSeq) return
    await stage.loadFromArrayBuffer(base64ToArrayBuffer(b64))
    if (seq !== avatarSeq) return
    stage.setView(store.config.view)
    loadedName = name
    store.stageError = ''
    store.hint = ''
  } catch (e) {
    store.stageError = e instanceof Error ? e.message : String(e)
  }
}

watch(() => store.config.modelPath, (name) => {
  if (name) void loadAvatar(name)
})

watch(() => store.config.view, (v) => {
  stage?.setView(v)
}, { deep: true })

async function placeWindow(force = false) {
  try {
    if (!force) {
      const [x, y] = await WindowService.GetPosition()
      if (x !== 0 || y !== 0) return
    }
    const screen = await Screens.GetPrimary()
    const wa = screen.WorkArea
    const px = wa.X + Math.max(0, wa.Width - WIN_W - 24)
    const py = wa.Y + Math.max(0, wa.Height - WIN_H - 24)
    await WindowService.SetPosition(px, py)
  } catch {
    /* ignore */
  }
}

async function readMotionFile(file: string): Promise<ArrayBuffer> {
  const b64 = await ConfigService.ReadMotionModel(file)
  return base64ToArrayBuffer(b64)
}

async function refreshMotions() {
  try {
    const list = (await ConfigService.ListMotionModels()) ?? []
    store.motions = list
    stage?.setMotionLibrary(list, readMotionFile)
  } catch {
    /* 动作目录读取失败不阻塞主流程 */
  }
}

async function refreshFromSettings() {
  try {
    store.config = await ConfigService.GetView()
    store.gateway = await LLMService.GetState()
    store.avatars = (await ConfigService.ListAvatarModels()) ?? []
    store.hasAvatar = store.avatars.length > 0
    await refreshMotions()
  } catch {
    /* ignore */
  }
}

async function bootstrap() {
  try {
    store.config = await ConfigService.GetView()
    store.gateway = await LLMService.GetState()
    store.avatars = (await ConfigService.ListAvatarModels()) ?? []
    store.hasAvatar = store.avatars.length > 0
    await refreshMotions()
    store.ui.clickThrough = await WindowService.IsClickThrough().catch(() => false)
    try {
      const statuses = (await ShortcutService.LastShortcutStatuses()) ?? []
      const failed = statuses.filter((s) => !s.ok)
      if (failed.length > 0) {
        store.hint = t('main.shortcutOccupied', { list: failed.map((s) => s.accelerator).join(', ') })
      }
    } catch {
      /* ignore */
    }
    if (!store.config.modelPath && store.avatars.length > 0) {
      await ConfigService.SaveSelectedModel(store.avatars[0])
      store.config = await ConfigService.GetView()
    }
    if (store.config.modelPath) {
      await loadAvatar(store.config.modelPath)
    } else {
      store.hint = t('main.noModel')
    }
  } catch (e) {
    store.stageError = e instanceof Error ? e.message : String(e)
  }
  store.ready = true
}

onMounted(() => {
  if (canvasEl.value) {
    try {
      stage = new VRMStage(canvasEl.value)
      setStage(stage)
      stage.start()
    } catch (e) {
      // 旧版 WebKitGTK（如 2.38）没有 WebGL2，three r163+ 无法创建渲染器；
      // 降级为仅显示提示，对话/设置等其余功能照常可用。
      console.error(e)
      store.stageError = t('main.webglUnavailable')
    }
  }

  const onMove = (e: MouseEvent) => {
    if (gazeSeen) return
    const nx = (e.clientX / Math.max(1, window.innerWidth) - 0.5) * 2
    const ny = (e.clientY / Math.max(1, window.innerHeight) - 0.5) * 2
    stage?.setLookAt(nx, ny)
  }
  window.addEventListener('mousemove', onMove)
  removeMouse = () => window.removeEventListener('mousemove', onMove)

  unsubs.push(Events.On('ui:panel', (ev) => {
    const d = ev.data as { name?: string; open?: boolean } | null
    if (!d?.name) return
    if (d.name === 'chat') store.ui.chatOpen = !!d.open
    if (d.name === 'translate') store.ui.translateOpen = !!d.open
  }))
  unsubs.push(Events.On('ui:chat-reply', (ev) => {
    const d = ev.data as { text?: string; kind?: string; provider?: string } | null
    if (!d?.text) return
    pushMessage({ role: 'assistant', text: d.text, kind: d.kind, provider: d.provider })
  }))
  unsubs.push(Events.On('config:changed', () => void refreshFromSettings()))
  unsubs.push(Events.On('ui:settings-closed', () => (store.ui.settingsOpen = false)))
  unsubs.push(Events.On('ui:channel-changed', (ev) => {
    if (ev.data) store.gateway = ev.data as typeof store.gateway
  }))
  unsubs.push(Events.On('voice:audio', (ev) => {
    const d = ev.data as { base64?: string; volume?: number } | null
    if (!d?.base64) return
    if (store.ui.napping) {
      store.ui.napping = false
      stage?.wake()
    }
    store.ui.speaking = true
    stage?.setSpeaking(true)
    void playWav(
      d.base64,
      d.volume ?? store.config.voice.volume,
      (rms, low, mid, high) => stage?.setMouthBands(rms, low, mid, high),
      () => {
        store.ui.speaking = false
        stage?.setSpeaking(false)
      },
      (shapes) => stage?.setMouthShapes(shapes),
    ).catch(() => {
      store.ui.speaking = false
      stage?.setSpeaking(false)
    })
  }))
  unsubs.push(Events.On('voice:stop', () => {
    stopPlayback()
    store.ui.speaking = false
    stage?.setSpeaking(false)
  }))
  unsubs.push(Events.On('companion:idle', (ev) => {
    const d = ev.data as { napping?: boolean } | null
    const napping = !!d?.napping
    store.ui.napping = napping
    if (napping) {
      stage?.startNap()
    } else {
      stage?.wake()
    }
  }))
  unsubs.push(Events.On('companion:nap-preview', () => {
    store.ui.napping = true
    stage?.startNap()
    window.setTimeout(() => {
      if (store.ui.napping) {
        store.ui.napping = false
        stage?.wake()
      }
    }, 9000)
  }))
  unsubs.push(Events.On('ui:click-through-changed', (ev) => {
    store.ui.clickThrough = !!ev.data
  }))
  unsubs.push(Events.On('gaze:move', (ev) => {
    const d = ev.data as { nx?: number; ny?: number } | null
    if (!d || typeof d.nx !== 'number' || typeof d.ny !== 'number') return
    gazeSeen = true
    stage?.setLookAt(d.nx, d.ny)
  }))
  unsubs.push(Events.On('ui:voice-input', () => {
    void WindowService.ShowChat()
    void Events.Emit('chat:voice-input', {})
  }))
  unsubs.push(Events.On('llm:fallback', () => {
    const msg = t('main.toolFallback')
    store.hint = msg
    window.setTimeout(() => {
      if (store.hint === msg) store.hint = ''
    }, 4000)
  }))
  unsubs.push(Events.On('ui:plugin-toast', (ev) => {
    const text = (ev.data as { text?: string } | null)?.text
    if (!text) return
    store.hint = text
    window.setTimeout(() => {
      if (store.hint === text) store.hint = ''
    }, 3500)
  }))
  unsubs.push(Events.On('ui:translate-clipboard', () => {
    void (async () => {
      try {
        const text = ((await ClipboardService.GetText()) ?? '').trim()
        if (!text) {
          const msg = t('main.clipEmpty')
          store.hint = msg
          window.setTimeout(() => {
            if (store.hint === msg) store.hint = ''
          }, 3000)
          return
        }
        await WindowService.RequestTranslate(text)
      } catch {
        const msg = t('main.clipReadFailed')
        store.hint = msg
        window.setTimeout(() => {
          if (store.hint === msg) store.hint = ''
        }, 3000)
      }
    })()
  }))
  unsubs.push(Events.On('motion:library-changed', () => void refreshMotions()))
  unsubs.push(Events.On('stage:emotion', (ev) => {
    const emotion = (ev.data as { emotion?: string } | null)?.emotion
    if (emotion) stage?.setEmotion(emotion)
  }))
  unsubs.push(Events.On('stage:motion', (ev) => {
    const name = (ev.data as { name?: string } | null)?.name
    if (name) stage?.playMotion(name)
  }))
  unsubs.push(Events.On('motion:preview', (ev) => {
    const name = (ev.data as { name?: string } | null)?.name
    if (!name) return
    void refreshMotions().then(() => stage?.playMotion(name))
  }))
  unsubs.push(Events.On('ui:reload-model', () => {
    loadedName = ''
    if (store.config.modelPath) void loadAvatar(store.config.modelPath)
  }))
  unsubs.push(Events.On('ui:reset-position', () => void placeWindow(true)))

  maskTimer = window.setInterval(() => void pushHitMask(), 150)
  void pushHitMask()

  void placeWindow()
  void bootstrap()
})

onBeforeUnmount(() => {
  if (maskTimer) window.clearInterval(maskTimer)
  for (const off of unsubs) off()
  removeMouse?.()
  stage?.destroy()
  setStage(null)
})
</script>

<template>
  <div class="app">
    <canvas
      ref="canvasEl"
      class="stage"
      @pointerdown="onCanvasPointerDown"
      @pointerup="onCanvasPointerUp"
    />
    <div v-if="store.ui.napping" class="zzz" aria-hidden="true">Z z z</div>
    <div v-if="store.hint && !store.stageError" class="toast" @pointerdown.stop>{{ store.hint }}</div>
    <div v-if="store.stageError" class="toast error" @pointerdown.stop>{{ store.stageError }}</div>
    <ChatBubble />
    <Toolbar />
  </div>
</template>
