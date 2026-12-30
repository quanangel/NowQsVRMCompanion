<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import { store } from '../stores/app'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import * as PluginService from '../../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import type { PluginToolbarItem } from '../../bindings/nowqsvrmcompanion/internal/plugin/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const pluginButtons = ref<PluginToolbarItem[]>([])
const unsubs: Array<() => void> = []

const items = [
  {
    key: 'chat',
    label: 'toolbar.chat',
    title: 'toolbar.chatTitle',
    action: () => {
      void WindowService.ToggleChat()
    },
  },
  {
    key: 'settings',
    label: 'toolbar.settings',
    title: 'toolbar.settingsTitle',
    action: () => {
      store.ui.settingsOpen = true
      void WindowService.ShowSettings()
    },
  },
  { key: 'hide', label: 'toolbar.hide', title: 'toolbar.hideTitle', action: () => WindowService.Hide() },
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
    store.hint = t('toolbar.pluginFailed', { err: e instanceof Error ? e.message : String(e) })
    window.setTimeout(() => {
      store.hint = ''
    }, 4000)
  }
}

// 窗口重新获焦时兜底对账：事件在后台窗口偶发漏收时也能恢复插件按钮
function refreshPluginButtons() {
  void loadPluginButtons()
}

onMounted(() => {
  void loadPluginButtons()
  window.addEventListener('focus', refreshPluginButtons)
  unsubs.push(Events.On('plugins:changed', () => void loadPluginButtons()))
})

onBeforeUnmount(() => {
  window.removeEventListener('focus', refreshPluginButtons)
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
          || (item.key === 'settings' && store.ui.settingsOpen),
      }"
      :title="t(item.title)"
      @click="item.action"
    >
      {{ t(item.label) }}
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