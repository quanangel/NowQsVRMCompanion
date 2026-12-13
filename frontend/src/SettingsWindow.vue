<script setup lang="ts">
import { onMounted, onBeforeUnmount } from 'vue'
import { Events } from '@wailsio/runtime'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as LLMService from '../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import { store } from './stores/app'
import SettingsPanel from './ui/SettingsPanel.vue'

const unsubs: Array<() => void> = []

async function refresh() {
  try {
    store.config = await ConfigService.GetView()
    store.gateway = await LLMService.GetState()
    store.avatars = (await ConfigService.ListAvatarModels()) ?? []
    store.hasAvatar = store.avatars.length > 0
    store.motions = (await ConfigService.ListMotionModels()) ?? []
  } catch {
    /* ignore */
  }
}

onMounted(() => {
  void refresh()
  unsubs.push(Events.On('config:changed', () => void refresh()))
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="settings-window">
    <SettingsPanel standalone />
  </div>
</template>