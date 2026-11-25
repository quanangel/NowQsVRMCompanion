<script setup lang="ts">
import * as WindowService from '../bindings/nowqsvrmcompanion/windowservice'
import SkillsManager from './ui/SkillsManager.vue'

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
      <div class="settings-header" title="按住标题栏可拖动窗口">
        <span class="chat-title">技能管理</span>
        <button class="icon-btn" title="关闭" @click="close">×</button>
      </div>
      <div class="settings-body">
        <SkillsManager />
      </div>
    </div>
  </div>
</template>