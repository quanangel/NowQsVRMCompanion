<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { store } from '../stores/app'
import { sendUserMessage } from '../agent/core'
import { toggleVoiceInput } from '../voice/voiceInput'
import * as WindowService from '../../bindings/vrm-companion/windowservice'

const props = withDefaults(defineProps<{ standalone?: boolean }>(), { standalone: false })

async function closePanel() {
  if (props.standalone) {
    await WindowService.HideChat()
  } else {
    store.ui.chatOpen = false
  }
}

const listEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLTextAreaElement | null>(null)

watch(
  () => store.chat.messages.length,
  async () => {
    await nextTick()
    listEl.value?.scrollTo({ top: listEl.value.scrollHeight })
  },
)

watch(
  () => store.ui.chatOpen,
  async (open) => {
    if (open) {
      await nextTick()
      inputEl.value?.focus()
    }
  },
)

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    void sendUserMessage(store.chat.draft)
  }
}

function providerLabel(m: { kind?: string; provider?: string }): string {
  if (m.kind === 'cloud') return '云端'
  if (m.kind === 'local') return '本地'
  return ''
}
</script>

<template>
  <Transition name="panel">
    <div v-if="props.standalone || store.ui.chatOpen" class="chat-panel" :class="{ standalone: props.standalone }" @pointerdown.stop>
      <div class="chat-header">
        <span class="chat-title">对话</span>
        <span class="chat-status" :class="store.gateway.activeKind">
          {{ store.gateway.offlineOnly ? '离线' : (store.gateway.activeKind === 'cloud' ? '云端' : '本地') }}
        </span>
        <button class="icon-btn" title="关闭" @click="closePanel">×</button>
      </div>

      <div ref="listEl" class="chat-list">
        <div v-if="store.chat.messages.length === 0" class="chat-empty">
          和小伴聊聊吧 · 输入 /tr 前缀可翻译
        </div>
        <div
          v-for="m in store.chat.messages"
          :key="m.id"
          class="chat-row"
          :class="m.role"
        >
          <div class="chat-bubble-row">
            <span v-if="m.role === 'assistant' && providerLabel(m)" class="msg-badge">
              {{ providerLabel(m) }}
            </span>
            <div class="msg" :class="{ error: !!m.error }">
              <span v-if="m.streaming && !m.text" class="bubble-cursor">▍</span>
              {{ m.text }}
              <span v-if="m.streaming && m.text" class="bubble-cursor">▍</span>
            </div>
          </div>
          <div v-if="m.error" class="msg-error">{{ m.error }}</div>
        </div>
      </div>

      <div class="chat-input-row">
        <button
          class="mode-btn"
          :class="{ on: store.ui.listening }"
          :title="store.ui.listening ? '正在聆听…点击取消' : '语音输入（最长 60 秒）'"
          @click="toggleVoiceInput"
        >
          {{ store.ui.listening ? '听' : '话' }}
        </button>
        <textarea
          ref="inputEl"
          v-model="store.chat.draft"
          class="chat-input"
          rows="1"
          placeholder="说点什么…（Enter 发送）"
          :disabled="store.ui.busy"
          @keydown="onKeydown"
        />
        <button
          class="send-btn"
          :disabled="store.ui.busy || !store.chat.draft.trim()"
          @click="sendUserMessage(store.chat.draft)"
        >
          发送
        </button>
      </div>
    </div>
  </Transition>
</template>
