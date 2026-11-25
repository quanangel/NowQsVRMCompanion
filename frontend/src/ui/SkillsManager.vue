<script setup lang="ts">
import { onMounted, ref } from 'vue'
import * as SkillService from '../../bindings/nowqsvrmcompanion/skillservice'
import type { SkillInfo } from '../../bindings/nowqsvrmcompanion/models'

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
    skillError.value = `读取技能失败：${e}`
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
    flash(`已安装技能：${id}`)
  } catch (err) {
    skillError.value = `安装失败：${err}`
  } finally {
    busy.value = false
  }
}

async function deleteSkill(sk: SkillInfo) {
  if (!window.confirm(`确定删除技能「${sk.name}」？此操作不可撤销。`)) return
  busy.value = true
  try {
    await SkillService.DeleteSkill(sk.id)
    await loadSkills()
    flash(`已删除技能：${sk.name}`)
  } catch (e) {
    skillError.value = `删除失败：${e}`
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
    <h3>技能</h3>
    <div v-if="note" class="settings-note">{{ note }}</div>
    <div class="row">
      <label class="check">
        <input type="checkbox" v-model="skillsAutoUse" :disabled="busy" @change="saveSkillsAutoUse" />
        允许模型自动选择技能
      </label>
      <span class="hint">关闭后仍可在对话输入 /skill &lt;id&gt; &lt;请求&gt; 手动调用</span>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="busy" @click="loadSkills(true)">刷新</button>
      <button class="mini-btn" :disabled="busy" @click="openSkillsDir">打开目录</button>
      <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
        安装 zip
        <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installSkillZip" />
      </label>
    </div>
    <div v-if="skills.length === 0" class="hint">
      暂无技能。技能是包含 SKILL.md 的目录，也可打包成 zip 安装到 %APPDATA%\NowQsVRMCompanion\skills\&lt;id&gt;\
    </div>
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
        <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="deleteSkill(sk)">删除</button>
      </div>
      <div class="hint">使用：/skill {{ sk.id }} &lt;你的请求&gt;</div>
    </div>
    <div v-if="skillError" class="hint" style="color: #ffb4b4">{{ skillError }}</div>
    <div v-for="sk in skills.filter((x) => x.error)" :key="sk.id + '-err'" class="hint" style="color: #ffb4b4">
      {{ sk.name || sk.id }}：{{ sk.error }}
    </div>
    <div class="hint">
      技能格式：SKILL.md（YAML frontmatter：name/description/version）+ 正文说明；对话中用 /skill 调用，或开启自动选择后由模型决定
    </div>
  </section>
</template>