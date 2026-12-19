<script setup lang="ts">
import { ref } from 'vue'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import PluginsManager from './ui/PluginsManager.vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const note = ref('')

async function close() {
  try {
    await WindowService.HidePlugins()
  } catch {
    /* ignore */
  }
}
</script>

<template>
  <div class="settings-window plugins-window">
    <div class="settings">
      <div class="settings-header" :title="t('settings.dragHint')">
        <span class="chat-title">{{ t('plugins.title') }}</span>
        <button class="icon-btn" :title="t('common.close')" @click="close">×</button>
      </div>
      <div class="settings-body">
        <PluginsManager @note="note = $event" />
      </div>
      <div class="settings-note plugin-statusbar" role="status" aria-live="polite" :title="note">{{ note }}</div>
    </div>
  </div>
</template>