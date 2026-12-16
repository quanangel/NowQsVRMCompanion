<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { Events } from '@wailsio/runtime'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as LLMService from '../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import { store } from './stores/app'
import { pushMessage } from './stores/app'
import ChatPanel from './ui/ChatPanel.vue'
import { toggleVoiceInput } from './voice/voiceInput'
import { speak } from './voice/tts'
import { loadHistory, saveHistory } from './history'

const unsubs: Array<() => void> = []

async function refreshMotions() {
  try {
    store.motions = (await ConfigService.ListMotionModels()) ?? []
  } catch {
    /* ignore */
  }
}

async function refresh() {
  try {
    store.config = await ConfigService.GetView()
    store.gateway = await LLMService.GetState()
  } catch {
    /* ignore */
  }
  await refreshMotions()
}

onMounted(() => {
  void loadHistory()
  void refresh()
  unsubs.push(Events.On('config:changed', () => void refresh()))
  unsubs.push(Events.On('motion:library-changed', () => void refreshMotions()))
  unsubs.push(Events.On('chat:voice-input', () => void toggleVoiceInput()))
  unsubs.push(Events.On('chat:append', (ev) => {
    const d = ev.data as { text?: string; speak?: boolean } | null
    if (!d?.text) return
    pushMessage({ role: 'assistant', text: d.text })
    if (d.speak || store.config.voice.ttsEnabled) {
      speak(d.text).catch(() => undefined)
    }
    void saveHistory()
  }))
  unsubs.push(Events.On('chat:fill', (ev) => {
    const text = (ev.data as { text?: string } | null)?.text ?? ''
    if (text) store.chat.draft = text
  }))
  unsubs.push(Events.On('chat:history-cleared', () => {
    store.chat.messages = []
  }))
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