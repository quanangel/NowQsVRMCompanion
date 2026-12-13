<script setup lang="ts">
import { onMounted, ref } from 'vue'
import * as SkillService from '../../bindings/nowqsvrmcompanion/internal/skill/skillservice'
import type { SkillInfo } from '../../bindings/nowqsvrmcompanion/internal/skill/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const skills = ref<SkillInfo[]>([])
const skillError = ref('')
const skillsAutoUse = ref(false)
const busy = ref(false)
const note = ref('')

function flash(msg: string) {
  note.value = msg
  setTimeout(() => {
    if (note.value === msg) note.value = ''
  }, 2500)
}

async function loadSkills(refresh = false) {
  skillError.value = ''
  try {
    skills.value = (refresh ? await SkillService.Reload() : await SkillService.ListSkills()) ?? []
  } catch (e) {
    skillError.value = t('skills.readFailed', { err: e })
  }
}

async function toggleSkill(sk: SkillInfo, enabled: boolean) {
  try {
    await SkillService.SetEnabled(sk.id, enabled)
    await loadSkills()
  } catch (e) {
    skillError.value = String(e)
  }
}

async function saveSkillsAutoUse() {
  try {
    await SkillService.SetAutoUse(skillsAutoUse.value)
  } catch (e) {
    skillError.value = String(e)
  }
}

async function openSkillsDir() {
  try {
    await SkillService.OpenSkillsDir()
  } catch (e) {
    skillError.value = String(e)
  }
}

async function installSkillZip(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  busy.value = true
  try {
    const buf = new Uint8Array(await file.arrayBuffer())
    let bin = ''
    const step = 0x8000
    for (let i = 0; i < buf.length; i += step) {
      bin += String.fromCharCode(...buf.subarray(i, i + step))
    }
    const id = await SkillService.InstallZipBase64(file.name, btoa(bin))
    await loadSkills(true)
    flash(t('skills.installed', { id }))
  } catch (err) {
    skillError.value = t('common.installFailed', { err })
  } finally {
    busy.value = false
  }
}

async function deleteSkill(sk: SkillInfo) {
  if (!window.confirm(t('skills.confirmDelete', { name: sk.name }))) return
  busy.value = true
  try {
    await SkillService.DeleteSkill(sk.id)
    await loadSkills()
    flash(t('skills.deleted', { name: sk.name }))
  } catch (e) {
    skillError.value = t('skills.deleteFailed', { err: e })
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void loadSkills()
  void SkillService.AutoUse().then((v) => (skillsAutoUse.value = !!v)).catch(() => undefined)
})
</script>

<template>
  <section class="sec">
    <h3>{{ t('skills.section') }}</h3>
    <div v-if="note" class="settings-note">{{ note }}</div>
    <div class="row">
      <label class="check">
        <input type="checkbox" v-model="skillsAutoUse" :disabled="busy" @change="saveSkillsAutoUse" />
        {{ t('skills.autoUse') }}
      </label>
      <span class="hint">{{ t('skills.autoUseHint') }}</span>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="busy" @click="loadSkills(true)">{{ t('settings.refresh') }}</button>
      <button class="mini-btn" :disabled="busy" @click="openSkillsDir">{{ t('common.openDir') }}</button>
      <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
        {{ t('common.installZip') }}
        <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installSkillZip" />
      </label>
    </div>
    <div v-if="skills.length === 0" class="hint">{{ t('skills.empty') }}</div>
    <div v-for="sk in skills" :key="sk.id" class="plugin-card">
      <div class="provider-item" :class="{ on: sk.enabled }">
        <label class="check">
          <input
            type="checkbox"
            :checked="sk.enabled"
            :disabled="busy || !!sk.error"
            @change="toggleSkill(sk, ($event.target as HTMLInputElement).checked)"
          />
          {{ sk.name }}
          <span class="p-fb">v{{ sk.version }}</span>
        </label>
        <span class="p-fb plugin-commands">{{ sk.description }}</span>
        <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="deleteSkill(sk)">{{ t('chat.del') }}</button>
      </div>
      <div class="hint">{{ t('skills.usage', { id: sk.id }) }}</div>
    </div>
    <div v-if="skillError" class="hint" style="color: #ffb4b4">{{ skillError }}</div>
    <div v-for="sk in skills.filter((x) => x.error)" :key="sk.id + '-err'" class="hint" style="color: #ffb4b4">
      {{ t('common.itemError', { name: sk.name || sk.id, err: sk.error }) }}
    </div>
    <div class="hint">{{ t('skills.formatHint') }}</div>
  </section>
</template>