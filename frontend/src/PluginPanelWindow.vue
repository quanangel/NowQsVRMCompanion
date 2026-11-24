<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import * as PluginService from '../bindings/nowqsvrmcompanion/pluginservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/windowservice'
import type { PluginInfo } from '../bindings/nowqsvrmcompanion/models'

const pluginId = new URLSearchParams(window.location.search).get('plugin') ?? ''
const html = ref('')
const title = ref('插件面板')
const iframeEl = ref<HTMLIFrameElement | null>(null)
let plugin: PluginInfo | null = null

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
  post({ vrc: true, type: 'init', pluginId })
}

async function onMessage(e: MessageEvent) {
  if (!iframeEl.value || e.source !== iframeEl.value.contentWindow) return
  const d = e.data as Record<string, unknown> | null
  if (!d || d.vrc !== true) return

  switch (d.type) {
    case 'ready':
      post({ vrc: true, type: 'init', pluginId })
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
      void WindowService.HidePluginPanel(pluginId)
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
  <div class="plugin-panel">
    <div class="plugin-titlebar">
      <span class="plugin-title">{{ title }}</span>
      <button class="icon-btn" title="关闭" @click="WindowService.HidePluginPanel(pluginId)">×</button>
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