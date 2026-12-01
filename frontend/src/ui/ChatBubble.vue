<script setup lang="ts">
import { computed, ref } from 'vue'
import { lastAssistant, store } from '../stores/app'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const dismissed = ref(0)
const current = computed(() => {
  // 对话窗口开启时回复只在对话里展示，主窗口不再叠气泡
  if (store.ui.chatOpen) return null
  const msg = lastAssistant()
  if (!msg || msg.id === dismissed.value || !msg.text.trim()) return null
  return msg
})

function dismiss() {
  if (current.value) dismissed.value = current.value.id
}

const providerLabel = computed(() => {
  if (current.value?.kind === 'cloud') return t('chat.cloud')
  if (current.value?.provider) return t('chat.local')
  return ''
})
</script>

<template>
  <Transition name="bubble">
    <div v-if="current" class="bubble" @pointerdown.stop>
      <span v-if="providerLabel" class="bubble-badge">{{ providerLabel }}</span>
      <span v-if="current.streaming" class="bubble-cursor">▍</span>
      <span class="bubble-text">{{ current.text }}</span>
      <span v-if="current.error" class="bubble-error">{{ current.error }}</span>
      <button class="bubble-close" :title="t('common.close')" @click="dismiss">×</button>
    </div>
  </Transition>
</template>
