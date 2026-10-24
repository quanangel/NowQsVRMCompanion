<script setup lang="ts">
import { store } from '../stores/app'
import { speak } from '../voice/tts'

async function copyResult() {
  try {
    await navigator.clipboard.writeText(store.translate.result)
  } catch {
    /* ignore */
  }
}

async function readResult() {
  try {
    await speak(store.translate.result)
  } catch {
    /* ignore */
  }
}
</script>

<template>
  <Transition name="panel">
    <div v-if="store.ui.translateOpen" class="translate-card" @pointerdown.stop>
      <div class="tr-header">
        <span class="tr-title">翻译 → {{ store.translate.target || '—' }}</span>
        <span v-if="store.translate.streaming" class="tr-streaming">…</span>
        <div class="tr-actions">
          <button class="icon-btn" title="朗读译文" @click="readResult">读</button>
          <button class="icon-btn" title="复制译文" @click="copyResult">抄</button>
          <button class="icon-btn" title="关闭" @click="store.ui.translateOpen = false">×</button>
        </div>
      </div>
      <div class="tr-source">{{ store.translate.source }}</div>
      <div class="tr-result" :class="{ empty: !store.translate.result }">
        {{ store.translate.result || (store.translate.streaming ? '翻译中…' : '暂无译文') }}
      </div>
      <div v-if="store.translate.error" class="tr-error">{{ store.translate.error }}</div>
    </div>
  </Transition>
</template>
