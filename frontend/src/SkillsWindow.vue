<script setup lang="ts">
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import SkillsManager from './ui/SkillsManager.vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

async function close() {
  try {
    await WindowService.HideSkills()
  } catch {
    /* ignore */
  }
}
</script>

<template>
  <div class="settings-window">
    <div class="settings">
      <div class="settings-header" :title="t('settings.dragHint')">
        <span class="chat-title">{{ t('skills.title') }}</span>
        <button class="icon-btn" :title="t('common.close')" @click="close">×</button>
      </div>
      <div class="settings-body">
        <SkillsManager />
      </div>
    </div>
  </div>
</template>