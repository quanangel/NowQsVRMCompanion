<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events, System, Window } from '@wailsio/runtime'
import * as PluginService from '../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import type { PluginInfo } from '../bindings/nowqsvrmcompanion/internal/plugin/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const query = new URLSearchParams(window.location.search)
const pluginId = query.get('plugin') ?? ''
// 子页面窗口（编辑/单便签视图）与面板共用本组件，靠 page/kind/id 区分
const page = query.get('page') ?? ''
const kind = query.get('kind') ?? ''
const itemId = query.get('id') ?? ''
// 无标题栏模式（选区覆盖层等整窗 UI）：open 参数 chrome=false 经 URL 下发
const chrome = query.get('chrome') !== '0'
const html = ref('')
const title = ref(page ? t('pp.window') : t('pp.panel'))
// 置顶按钮渲染在标题栏关闭按钮旁；状态由插件 UI 经 pin 消息声明（面板偏好持久化在插件侧）
const pinVisible = ref(false)
const pinOn = ref(false)
// 说明开关按钮（置顶旁「?」）：插件 UI 经 help 消息声明可见/状态，点击经 help-toggle 下发
const helpVisible = ref(false)
const helpOn = ref(false)
// 标题栏自定义动作（插件经 titlebar 消息声明，如视频工厂的「设置」）：点击经 titlebar-action 回传插件
type TitlebarAction = { id: string; icon: string; title: string }
const titlebarActions = ref<TitlebarAction[]>([])
// 标题栏最小化按钮（插件经 titlebar 消息声明 minimize=true 时显示）
const minimizeVisible = ref(false)
// 窗口可见度（插件 UI 滑杆下发）：窗口背景透明，根节点 CSS opacity 即整窗透显程度
const opacity = ref(1)
// 主题（设置→通用）：light 白底玻璃 / dark 深色；宿主与插件 UI 同步跟随
const theme = ref('light')
// 生效语言（zh/en）：随 init 下发，config:changed 时经 language 消息活刷新
const language = ref('zh')
const unsubs: Array<() => void> = []
async function loadTheme() {
  try {
    const v = await ConfigService.GetView()
    theme.value = v.ui.theme === 'dark' ? 'dark' : 'light'
    post({ vrc: true, type: 'theme', theme: theme.value })
  } catch {
    /* 保持默认浅色 */
  }
  try {
    language.value = (await ConfigService.EffectiveLanguage()) === 'en' ? 'en' : 'zh'
    post({ vrc: true, type: 'language', language: language.value })
  } catch {
    /* 保持默认中文 */
  }
}
const iframeEl = ref<HTMLIFrameElement | null>(null)
// iframe 重建键：插件更新时递增，强制丢弃旧 srcdoc/JS 上下文并加载新版本页面
const frameKey = ref(0)
let plugin: PluginInfo | null = null
// 主面板标题是否被插件经桥 title 消息接管（接管后宿主不重解析，插件语言切换时自行重发）
let titleFromPlugin = false

function closeSelf() {
  if (page) void WindowService.ClosePluginPage(pluginId, page, kind, itemId)
  else void WindowService.HidePluginPanel(pluginId)
}

function triggerTitlebarAction(a: TitlebarAction) {
  post({ vrc: true, type: 'titlebar-action', id: a.id })
}

function minimizeSelf() {
  void Window.Minimise()
}

// 右下拖角调整窗口大小：pointermove 实时 SetSize，pointerup 经 size-save 交插件持久化
let gripActive = false // 防拖拽中二次 pointerdown 叠加 handler
function onGripDown(e: PointerEvent) {
  if (!page || gripActive) return
  gripActive = true
  e.preventDefault()
  // 捕获指针：拖拽经过 iframe 时 move/up 仍回到宿主
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  const sx = e.screenX
  const sy = e.screenY
  const sw = window.innerWidth
  const sh = window.innerHeight
  let cw = sw
  let ch = sh
  const move = (ev: PointerEvent) => {
    // screenX 在高 DPI 下为小数，Go int 参数拒收小数→必须取整
    cw = Math.round(Math.min(1600, Math.max(260, sw + ev.screenX - sx)))
    ch = Math.round(Math.min(1200, Math.max(260, sh + ev.screenY - sy)))
    void WindowService.SetPluginPageSize(pluginId, page, kind, itemId, cw, ch)
  }
  const up = () => {
    gripActive = false
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    window.removeEventListener('pointercancel', up) // 触摸/笔/OS 中断也须解绑，免悬停即 resize
    post({ vrc: true, type: 'size-save', width: cw, height: ch })
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
  window.addEventListener('pointercancel', up)
}

async function init() {
  try {
    const list = (await PluginService.ListPlugins()) ?? []
    plugin = list.find((p) => p.id === pluginId) ?? null
  } catch {
    plugin = null
  }
  title.value = plugin?.panel?.title || plugin?.name || t('pp.panel')
  // 同步 Win32 标题：WebView2 会用 document.title（空）覆盖创建时的 Title 选项，
  // 导致任务栏/冒烟按标题找窗失败；子页面经桥 title 消息同路径。
  void Window.SetTitle(title.value)
  try {
    html.value = await PluginService.ReadPanelHTML(pluginId)
    WindowService.DebugLog('html bytes=' + html.value.length + ' page=' + page)
  } catch (err) {
    WindowService.DebugLog('html err=' + String(err) + ' page=' + page)
    html.value = `<body style="color:#ffb4b4;font-family:sans-serif;padding:16px">${t('pp.loadFailed', { err: String(err) })}</body>`
  }
}

function post(msg: unknown) {
  iframeEl.value?.contentWindow?.postMessage(msg, '*')
}

// 清单双语文案活刷新（语言切换/插件重载经 plugins:changed）：重取插件元数据，
// 主面板标题按 manifest 重解析；子页面标题由插件经 title 消息下发（语言切换时插件自行重发）。
async function refreshMeta() {
  try {
    const list = (await PluginService.ListPlugins()) ?? []
    plugin = list.find((p) => p.id === pluginId) ?? null
  } catch {
    return
  }
  if (!page && !titleFromPlugin && plugin) {
    title.value = plugin.panel?.title || plugin.name || t('pp.panel')
    void Window.SetTitle(title.value)
  }
}

// 更新/重装本插件：重置标题栏接管状态并按新版本 HTML 重建 iframe（强制重载页面与脚本）。
async function reloadPlugin() {
  if (page) {
    // 子页面由宿主在更新时关闭；若事件先到，这里兜底关闭自身
    closeSelf()
    return
  }
  titleFromPlugin = false
  pinVisible.value = false
  pinOn.value = false
  helpVisible.value = false
  helpOn.value = false
  titlebarActions.value = []
  minimizeVisible.value = false
  opacity.value = 1
  html.value = ''
  frameKey.value++
  await init()
}

type PluginChange = { id?: string; action?: string; version?: string }

function onPluginsChanged(ev: unknown) {
  const d = (((ev as { data?: PluginChange } | null)?.data) ?? {}) as PluginChange
  if (!d.id) {
    // 语言切换/手动重载等全量刷新：只更新元数据，不重载 iframe（保留插件状态）
    void refreshMeta()
    return
  }
  if (d.id !== pluginId) return
  if (d.action === 'uninstalled') {
    closeSelf()
    return
  }
  if (d.action === 'updated' || d.action === 'installed') {
    void reloadPlugin()
  }
}

function onIframeLoad() {
  WindowService.DebugLog('iframe load page=' + page + ' chrome=' + chrome)
  post({ vrc: true, type: 'init', pluginId, page, kind, id: itemId, theme: theme.value, language: language.value })
}

async function onMessage(e: MessageEvent) {
  if (!iframeEl.value || e.source !== iframeEl.value.contentWindow) return
  const d = e.data as Record<string, unknown> | null
  if (!d || d.vrc !== true) return
  WindowService.DebugLog('msg ' + String(d.type) + ' page=' + page)

  switch (d.type) {
    case 'ready':
      post({ vrc: true, type: 'init', pluginId, page, kind, id: itemId, theme: theme.value, language: language.value })
      break
    case 'title':
      title.value = String(d.text ?? '') || title.value
      if (!page) titleFromPlugin = true
      void Window.SetTitle(title.value)
      break
    case 'drag':
      // 无边框子页的拖动桥：iframe 内按下可拖区域时立即发 drag，宿主直接调用 Wails 原生拖动
      // （Linux GTK: gtk_window_begin_move_drag；macOS: performWindowDragWithEvent）。
      // Windows 继续由插件 sidecar 的 Win32 辅助进程处理，避免宿主与辅助进程同时移动窗口。
      if (!System.IsWindows()) System.invoke('wails:drag')
      break
    case 'topmost': {
      const on = !!d.on
      if (page) void WindowService.SetPluginPageTopmost(pluginId, page, kind, itemId, on)
      else void WindowService.SetPluginPanelTopmost(pluginId, on)
      break
    }
    case 'pin':
      pinVisible.value = true
      pinOn.value = !!d.on
      break
    case 'titlebar': {
      const list = Array.isArray(d.actions) ? (d.actions as Array<Record<string, unknown>>) : []
      titlebarActions.value = list
        .filter((a) => a && typeof a.id === 'string' && a.id)
        .map((a) => ({ id: String(a.id), icon: String(a.icon ?? ''), title: String(a.title ?? a.id) }))
        .slice(0, 4)
      minimizeVisible.value = d.minimize === true
      // 告知插件标题栏已接管按钮（插件据此隐藏面板内自带的设置/最小化/置顶按钮）
      post({ vrc: true, type: 'titlebar-ack' })
      break
    }
    case 'help':
      helpVisible.value = d.visible !== false
      helpOn.value = !!d.on
      break
    case 'opacity': {
      const v = Number(d.value)
      if (Number.isFinite(v)) opacity.value = Math.min(1, Math.max(0.2, v))
      break
    }
    case 'size': {
      const w = Number(d.width)
      const h = Number(d.height)
      if (page && Number.isFinite(w) && Number.isFinite(h)) {
        void WindowService.SetPluginPageSize(pluginId, page, kind, itemId, w, h)
      }
      break
    }
    case 'open':
      void WindowService.ShowPluginPage(
        pluginId,
        String(d.page ?? ''),
        String(d.kind ?? ''),
        String(d.id ?? ''),
        String(d.title ?? ''),
        Number(d.width) || 0,
        Number(d.height) || 0,
        d.chrome !== false,
        !!d.fullscreen,
      )
      break
    case 'invoke': {
      const name = String(d.name ?? '')
      const args = String(d.args ?? '')
      const allowed = (plugin?.commands ?? []).some((c) => c.name === name)
      if (!allowed) {
        WindowService.DebugLog('invoke undeclared ' + name + ' page=' + page)
        post({ vrc: true, type: 'result', id: d.id, error: t('pp.undeclared', { name }) })
        return
      }
      try {
        const res = await PluginService.InvokeCommand(name, args)
        post({ vrc: true, type: 'result', id: d.id, text: res?.text ?? '', speak: !!res?.speak })
      } catch (err) {
        WindowService.DebugLog('invoke err ' + name + ' ' + String(err) + ' page=' + page)
        post({ vrc: true, type: 'result', id: d.id, error: err instanceof Error ? err.message : String(err) })
      }
      break
    }
    case 'chat.append': {
      const text = String(d.text ?? '').trim()
      if (text) {
        void Events.Emit('chat:append', { text })
        void Events.Emit('ui:chat-reply', { text })
      }
      break
    }
    case 'toast': {
      const text = String(d.text ?? '').trim()
      if (text) void Events.Emit('ui:plugin-toast', { text })
      break
    }
    case 'close':
      closeSelf()
      break
  }
}

onMounted(() => {
  WindowService.DebugLog('mounted page=' + page + ' chrome=' + chrome + ' plugin=' + pluginId)
  window.addEventListener('message', onMessage)
  unsubs.push(Events.On('config:changed', () => void loadTheme()))
  unsubs.push(Events.On('plugins:changed', onPluginsChanged))
  void loadTheme()
  void init()
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  unsubs.forEach((u) => u())
})
</script>

<template>
  <div class="plugin-panel" :class="{ 'theme-dark': theme === 'dark', 'chrome-less': !chrome }" :style="{ opacity }">
    <div v-if="chrome" class="plugin-titlebar">
      <span class="plugin-title">{{ title }}</span>
      <button
        v-for="a in titlebarActions"
        :key="'act-' + a.id"
        class="icon-btn"
        :aria-label="a.title"
        :title="a.title"
        @click="triggerTitlebarAction(a)"
      ><svg v-if="a.icon === 'settings'" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" /></svg><svg v-else width="14" height="14" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg></button>
      <button
        v-if="pinVisible"
        class="icon-btn pin-btn"
        :class="{ on: pinOn }"
        :aria-label="pinOn ? t('pp.unpin') : t('pp.pin')"
        :title="pinOn ? t('pp.unpin') : t('pp.pin')"
        @click="post({ vrc: true, type: 'pin-toggle' })"
      ><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 4h6l-1 6 3 3v1H7v-1l3-3z" /><path d="M12 14v7" /></svg></button>
      <button
        v-if="helpVisible"
        class="icon-btn help-btn"
        :class="{ on: helpOn }"
        :aria-label="helpOn ? t('pp.hideHelp') : t('pp.showHelp')"
        :title="helpOn ? t('pp.hideHelp') : t('pp.showHelp')"
        @click="post({ vrc: true, type: 'help-toggle' })"
      ><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10" /><path d="M9.3 9a2.8 2.8 0 0 1 5.4 1c0 1.8-2.7 2.2-2.7 3.5" /><path d="M12 17h.01" /></svg></button>
      <button
        v-if="minimizeVisible"
        class="icon-btn"
        :aria-label="t('pp.minimize')"
        :title="t('pp.minimize')"
        @click="minimizeSelf"
      ><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M5 12h14" /></svg></button>
      <button class="icon-btn" :title="t('common.close')" @click="closeSelf">×</button>
    </div>
    <iframe
      :key="frameKey"
      ref="iframeEl"
      class="plugin-frame"
      :srcdoc="html"
      sandbox="allow-scripts allow-forms"
      referrerpolicy="no-referrer"
      @load="onIframeLoad"
    />
    <div v-if="page && chrome" class="plugin-grip" :title="t('pp.resize')" @pointerdown="onGripDown"></div>
  </div>
</template>