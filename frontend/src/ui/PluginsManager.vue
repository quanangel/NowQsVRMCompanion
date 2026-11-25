<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import * as PluginService from '../../bindings/nowqsvrmcompanion/pluginservice'
import * as WindowService from '../../bindings/nowqsvrmcompanion/windowservice'
import type { PluginInfo } from '../../bindings/nowqsvrmcompanion/models'

const plugins = ref<PluginInfo[]>([])
const pluginError = ref('')
const toolsEnabled = ref(false)
const busy = ref(false)
const note = ref('')
const unsubs: Array<() => void> = []

function flash(msg: string) {
  note.value = msg
  setTimeout(() => {
    if (note.value === msg) note.value = ''
  }, 2500)
}

async function loadPlugins(refresh = false) {
  pluginError.value = ''
  try {
    plugins.value = (refresh ? await PluginService.Reload() : await PluginService.ListPlugins()) ?? []
  } catch (e) {
    pluginError.value = `读取插件失败：${e}`
  }
}

async function openPluginSettings(p: PluginInfo) {
  try {
    await WindowService.ShowPluginSettings(p.id, p.name)
  } catch (e) {
    pluginError.value = `打开插件设置失败：${e}`
  }
}

async function openPluginPanel(p: PluginInfo) {
  try {
    await PluginService.OpenPanel(p.id)
  } catch (e) {
    pluginError.value = `打开插件面板失败：${e}`
  }
}

async function saveToolsEnabled() {
  try {
    await PluginService.SetToolsEnabled(toolsEnabled.value)
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function togglePlugin(p: PluginInfo, enabled: boolean) {
  try {
    await PluginService.SetEnabled(p.id, enabled)
    await loadPlugins()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function openPluginsDir() {
  try {
    await PluginService.OpenPluginsDir()
  } catch (e) {
    pluginError.value = String(e)
  }
}

async function installPluginZip(e: Event) {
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
    const id = await PluginService.InstallZipBase64(file.name, btoa(bin))
    await loadPlugins(true)
    flash(`已安装插件：${id}`)
  } catch (err) {
    pluginError.value = `安装失败：${err}`
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void loadPlugins()
  void PluginService.ToolsEnabled().then((v) => (toolsEnabled.value = !!v)).catch(() => undefined)
  unsubs.push(
    Events.On('plugins:changed', () => {
      if (plugins.value.length > 0) void loadPlugins()
    }),
  )
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <section class="sec">
    <h3>插件</h3>
    <div v-if="note" class="settings-note">{{ note }}</div>
    <div class="row">
      <label class="check">
        <input type="checkbox" v-model="toolsEnabled" :disabled="busy" @change="saveToolsEnabled" />
        启用 LLM 工具调用
      </label>
      <span class="hint">开启后插件命令可由模型自动调用（非流式；模型需支持 tools，90 秒无响应会自动回退普通对话）</span>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="busy" @click="loadPlugins(true)">刷新</button>
      <button class="mini-btn" :disabled="busy" @click="openPluginsDir">打开目录</button>
      <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
        安装 zip
        <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installPluginZip" />
      </label>
    </div>
    <div v-if="plugins.length === 0" class="hint">
      暂无插件。目录：%APPDATA%\NowQsVRMCompanion\plugins\&lt;id&gt;\manifest.json
    </div>
    <div v-for="p in plugins" :key="p.id" class="plugin-card">
      <div class="provider-item" :class="{ on: p.enabled }">
        <label class="check">
          <input
            type="checkbox"
            :checked="p.enabled"
            :disabled="busy || !!p.error"
            @change="togglePlugin(p, ($event.target as HTMLInputElement).checked)"
          />
          {{ p.name }}
          <span class="p-fb">v{{ p.version }}</span>
        </label>
        <span class="p-fb plugin-commands">{{ (p.commands ?? []).map((c) => '/' + c.name).join(' ') }}</span>
        <button v-if="p.panel" class="mini-btn" :disabled="busy" @click="openPluginPanel(p)">面板</button>
        <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="openPluginSettings(p)">设置</button>
      </div>
    </div>
    <div v-if="pluginError" class="hint" style="color: #ffb4b4">{{ pluginError }}</div>
    <div v-for="p in plugins.filter((x) => x.error)" :key="p.id + '-err'" class="hint" style="color: #ffb4b4">
      {{ p.name || p.id }}：{{ p.error }}
    </div>
    <div class="hint">
      插件以独立进程运行；每个插件在主界面最多显示 1 个按钮（默认隐藏），可在插件「设置」中开启并绑定快捷键；命令可在对话输入 /命令 或命令面板（Ctrl+Shift+Space）执行
    </div>
  </section>
</template>