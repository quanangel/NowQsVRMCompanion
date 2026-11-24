<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { Events } from '@wailsio/runtime'
import * as ConfigService from '../bindings/nowqsvrmcompanion/configservice'
import * as LLMService from '../bindings/nowqsvrmcompanion/llmservice'
import { store } from './stores/app'
import TranslatePanel from './ui/TranslatePanel.vue'
import { translateText } from './translate/translator'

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
  unsubs.push(Events.On('translate:request', (ev) => {
    const text = (ev.data as { text?: string } | null)?.text ?? ''
    if (text.trim()) void translateText(text)
  }))
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="panel-window">
    <TranslatePanel standalone />
  </div>
</template>