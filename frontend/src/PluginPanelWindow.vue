<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events, Window } from '@wailsio/runtime'
import * as PluginService from '../bindings/nowqsvrmcompanion/pluginservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/windowservice'
import type { PluginInfo } from '../bindings/nowqsvrmcompanion/models'

const query = new URLSearchParams(window.location.search)
const pluginId = query.get('plugin') ?? ''
// 子页面窗口（编辑/单便签视图）与面板共用本组件，靠 page/kind/id 区分
const page = query.get('page') ?? ''
const kind = query.get('kind') ?? ''
const itemId = query.get('id') ?? ''
const html = ref('')
const title = ref(page ? '插件窗口' : '插件面板')
// 置顶按钮渲染在标题栏关闭按钮旁；状态由插件 UI 经 pin 消息声明（面板偏好持久化在插件侧）
const pinVisible = ref(false)
const pinOn = ref(false)
// 窗口可见度（插件 UI 滑杆下发）：窗口背景透明，根节点 CSS opacity 即整窗透显程度
const opacity = ref(1)
const iframeEl = ref<HTMLIFrameElement | null>(null)
let plugin: PluginInfo | null = null

function closeSelf() {
  if (page) void WindowService.ClosePluginPage(pluginId, page, kind, itemId)
  else void WindowService.HidePluginPanel(pluginId)
}

async function init() {
  try {
    const list = (await PluginService.ListPlugins()) ?? []
    plugin = list.find((p) => p.id === pluginId) ?? null
  } catch {
    plugin = null
  }
  title.value = plugin?.panel?.title || plugin?.name || '插件面板'
  try {
    html.value = await PluginService.ReadPanelHTML(pluginId)
  } catch (err) {
    html.value = `<body style="color:#ffb4b4;font-family:sans-serif;padding:16px">面板加载失败：${String(err)}</body>`
  }
}

function post(msg: unknown) {
  iframeEl.value?.contentWindow?.postMessage(msg, '*')
}

function onIframeLoad() {
  post({ vrc: true, type: 'init', pluginId, page, kind, id: itemId })
}

async function onMessage(e: MessageEvent) {
  if (!iframeEl.value || e.source !== iframeEl.value.contentWindow) return
  const d = e.data as Record<string, unknown> | null
  if (!d || d.vrc !== true) return

  switch (d.type) {
    case 'ready':
      post({ vrc: true, type: 'init', pluginId, page, kind, id: itemId })
      break
    case 'title':
      title.value = String(d.text ?? '') || title.value
      void Window.SetTitle(title.value)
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
    case 'opacity': {
      const v = Number(d.value)
      if (Number.isFinite(v)) opacity.value = Math.min(1, Math.max(0.2, v))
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
      )
      break
    case 'invoke': {
      const name = String(d.name ?? '')
      const args = String(d.args ?? '')
      const allowed = (plugin?.commands ?? []).some((c) => c.name === name)
      if (!allowed) {
        post({ vrc: true, type: 'result', id: d.id, error: `未声明的命令：${name}` })
        return
      }
      try {
        const res = await PluginService.InvokeCommand(name, args)
        post({ vrc: true, type: 'result', id: d.id, text: res?.text ?? '', speak: !!res?.speak })
      } catch (err) {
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
  window.addEventListener('message', onMessage)
  void init()
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
})
</script>

<template>
  <div class="plugin-panel" :style="{ opacity }">
    <div class="plugin-titlebar">
      <span class="plugin-title">{{ title }}</span>
      <button
        v-if="pinVisible"
        class="icon-btn pin-btn"
        :class="{ on: pinOn }"
        :aria-label="pinOn ? '取消置顶' : '置顶'"
        :title="pinOn ? '取消置顶' : '置顶'"
        @click="post({ vrc: true, type: 'pin-toggle' })"
      >📌</button>
      <button class="icon-btn" title="关闭" @click="closeSelf">×</button>
    </div>
    <iframe
      ref="iframeEl"
      class="plugin-frame"
      :srcdoc="html"
      sandbox="allow-scripts allow-forms"
      referrerpolicy="no-referrer"
      @load="onIframeLoad"
    />
  </div>
</template>