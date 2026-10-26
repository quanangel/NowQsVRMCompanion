<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { Events } from '@wailsio/runtime'
import * as ConfigService from '../bindings/vrm-companion/configservice'
import * as LLMService from '../bindings/vrm-companion/llmservice'
import { store } from './stores/app'
import ChatPanel from './ui/ChatPanel.vue'
import { toggleVoiceInput } from './voice/voiceInput'

const unsubs: Array<() => void> = []

async function refresh() {
  try {
    store.config = await ConfigService.GetView()
    store.gateway = await LLMService.GetState()
  } catch {
    /* ignore */
  }
}

onMounted(() => {
  void refresh()
  unsubs.push(Events.On('config:changed', () => void refresh()))
  unsubs.push(Events.On('chat:voice-input', () => void toggleVoiceInput()))
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="panel-window">
    <ChatPanel standalone />
  </div>
</template>