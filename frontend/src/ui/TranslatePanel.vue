<script setup lang="ts">
import { ref } from 'vue'
import { store } from '../stores/app'
import { translateText } from '../translate/translator'
import { speak } from '../voice/tts'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

const { t } = useI18n()

async function closePanel() {
  if (props.standalone) {
    await WindowService.HideTranslate()
  } else {
    store.ui.translateOpen = false
  }
}

const inputEl = ref<HTMLTextAreaElement | null>(null)

function submit() {
  const text = store.translate.draft.trim()
  if (!text || store.translate.streaming) return
  void translateText(text)
}

function onKeydown(e: KeyboardEvent) {
  // IME 组合输入（如中文拼音）期间的回车是确认候选词，不应提交翻译。
  if (e.isComposing || e.keyCode === 229) return
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    submit()
  }
}

async function copyResult() {
  const text = store.translate.result.trim()
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    /* ignore */
  }
}

async function readResult() {
  const text = store.translate.result.trim()
  if (!text) return
  try {
    await speak(text)
  } catch {
    /* ignore */
  }
}
</script>

<template>
  <Transition name="panel">
    <div
      v-if="props.standalone || store.ui.translateOpen"
      class="chat-panel translate-panel"
      :class="{ standalone: props.standalone }"
      @pointerdown.stop
    >
      <div class="chat-header">
        <span class="chat-title">{{ t('translate.title') }}</span>
        <span class="chat-status">→ {{ store.translate.target || t('translate.auto') }}</span>
        <div class="tr-actions">
          <button class="icon-btn" :title="t('translate.readTitle')" @click="readResult">{{ t('translate.read') }}</button>
          <button class="icon-btn" :title="t('translate.copyTitle')" @click="copyResult">{{ t('translate.copy') }}</button>
          <button class="icon-btn" :title="t('common.close')" @click="closePanel">×</button>
        </div>
      </div>

      <div class="chat-list translate-list">
        <div v-if="!store.translate.source" class="chat-empty">{{ t('translate.empty') }}</div>
        <template v-else>
          <div class="tr-source">{{ store.translate.source }}</div>
          <div class="tr-result" :class="{ empty: !store.translate.result }">
            {{ store.translate.result || (store.translate.streaming ? t('translate.translating') : t('translate.noResult')) }}
            <span v-if="store.translate.streaming" class="bubble-cursor">▍</span>
          </div>
          <div v-if="store.translate.error" class="tr-error">{{ store.translate.error }}</div>
        </template>
      </div>

      <div class="chat-input-row">
        <textarea
          ref="inputEl"
          v-model="store.translate.draft"
          class="chat-input"
          rows="1"
          :placeholder="t('translate.placeholder')"
          :disabled="store.translate.streaming"
          @keydown="onKeydown"
        />
        <button
          class="send-btn"
          :disabled="store.translate.streaming || !store.translate.draft.trim()"
          @click="submit"
        >
          {{ t('translate.submit') }}
        </button>
      </div>
    </div>
  </Transition>
</template>