<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { Events } from '@wailsio/runtime'
import * as ConfigService from '../bindings/nowqsvrmcompanion/internal/config/configservice'
import * as LLMService from '../bindings/nowqsvrmcompanion/internal/agent/llmservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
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
  // 窗口首次加载可能错过 translate:request 事件，取宿主留存的待翻译文本兜底
  void (async () => {
    try {
      const pending = await WindowService.ConsumePendingTranslate()
      if (pending && !store.translate.active) void translateText(pending)
    } catch {
      /* ignore */
    }
  })()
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