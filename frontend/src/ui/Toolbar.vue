<script setup lang="ts">
import { store } from '../stores/app'
import * as WindowService from '../../bindings/vrm-companion/windowservice'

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
  </div>
</template>
