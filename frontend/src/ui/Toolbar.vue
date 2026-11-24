<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import * as WindowService from '../../bindings/nowqsvrmcompanion/windowservice'
import * as PluginService from '../../bindings/nowqsvrmcompanion/pluginservice'
import type { PluginToolbarItem } from '../../bindings/nowqsvrmcompanion/models'

const pluginButtons = ref<PluginToolbarItem[]>([])
const unsubs: Array<() => void> = []

const items = [
  {
    key: 'chat',
    label: '聊',
    title: '对话窗口',
    action: () => {
      void WindowService.ToggleChat()
    },
  },
  {
    key: 'settings',
    label: '设',
    title: '设置',
    action: () => {
      store.ui.settingsOpen = true
      void WindowService.ShowSettings()
    },
  },
  {
    key: 'click',
    label: '穿',
    title: '鼠标穿透',
    action: async () => {
      store.ui.clickThrough = !store.ui.clickThrough
      await WindowService.SetClickThrough(store.ui.clickThrough)
    },
  },
  { key: 'hide', label: '藏', title: '隐藏窗口', action: () => WindowService.Hide() },
]

async function loadPluginButtons() {
  try {
    pluginButtons.value = (await PluginService.GetToolbarItems()) ?? []
  } catch {
    pluginButtons.value = []
  }
}

async function runPlugin(item: PluginToolbarItem) {
  try {
    if (item.panel) {
      await PluginService.OpenPanel(item.pluginId)
      return
    }
    const res = await PluginService.InvokeCommand(item.command, '')
    const text = (res?.text ?? '').trim()
    if (text) {
      void Events.Emit('ui:chat-reply', { text })
      void Events.Emit('chat:append', { text, speak: !!res?.speak })
    }
  } catch (e) {
    store.hint = `插件命令失败：${e instanceof Error ? e.message : String(e)}`
    window.setTimeout(() => {
      store.hint = ''
    }, 4000)
  }
}

onMounted(() => {
  void loadPluginButtons()
  unsubs.push(Events.On('plugins:changed', () => void loadPluginButtons()))
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="toolbar" @pointerdown.stop>
    <button
      v-for="item in items"
      :key="item.key"
      class="tool-btn"
      :class="{
        active: (item.key === 'chat' && store.ui.chatOpen)
          || (item.key === 'settings' && store.ui.settingsOpen)
          || (item.key === 'click' && store.ui.clickThrough),
      }"
      :title="item.title"
      @click="item.action"
    >
      {{ item.label }}
    </button>
    <button
      v-for="p in pluginButtons"
      :key="p.pluginId + ':' + p.command"
      class="tool-btn"
      :title="p.title"
      @click="runPlugin(p)"
    >
      {{ p.label }}
    </button>
  </div>
</template>