<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import * as PluginService from '../../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as WindowService from '../../bindings/nowqsvrmcompanion/internal/window/windowservice'
import type { PluginInfo } from '../../bindings/nowqsvrmcompanion/internal/plugin/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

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
    pluginError.value = t('plugins.readFailed', { err: e })
  }
}

async function openPluginSettings(p: PluginInfo) {
  try {
    await WindowService.ShowPluginSettings(p.id, p.name)
  } catch (e) {
    pluginError.value = t('plugins.openSettingsFailed', { err: e })
  }
}

async function openPluginPanel(p: PluginInfo) {
  try {
    await PluginService.OpenPanel(p.id)
  } catch (e) {
    pluginError.value = t('plugins.openPanelFailed', { err: e })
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
    flash(t('plugins.installed', { id }))
  } catch (err) {
    pluginError.value = t('common.installFailed', { err })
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
    <h3>{{ t('plugins.section') }}</h3>
    <div v-if="note" class="settings-note">{{ note }}</div>
    <div class="row">
      <label class="check">
        <input type="checkbox" v-model="toolsEnabled" :disabled="busy" @change="saveToolsEnabled" />
        {{ t('plugins.toolsEnabled') }}
      </label>
      <span class="hint">{{ t('plugins.toolsHint') }}</span>
    </div>
    <div class="row">
      <button class="mini-btn" :disabled="busy" @click="loadPlugins(true)">{{ t('settings.refresh') }}</button>
      <button class="mini-btn" :disabled="busy" @click="openPluginsDir">{{ t('common.openDir') }}</button>
      <label class="mini-btn" :style="{ opacity: busy ? 0.5 : 1 }">
        {{ t('common.installZip') }}
        <input type="file" accept=".zip" style="display: none" :disabled="busy" @change="installPluginZip" />
      </label>
    </div>
    <div v-if="plugins.length === 0" class="hint">{{ t('plugins.empty') }}</div>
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
        <button v-if="p.panel" class="mini-btn" :disabled="busy" @click="openPluginPanel(p)">{{ t('plugins.panel') }}</button>
        <button class="mini-btn plugin-settings-btn" :disabled="busy" @click="openPluginSettings(p)">{{ t('plugins.settings') }}</button>
      </div>
    </div>
    <div v-if="pluginError" class="hint" style="color: #ffb4b4">{{ pluginError }}</div>
    <div v-for="p in plugins.filter((x) => x.error)" :key="p.id + '-err'" class="hint" style="color: #ffb4b4">
      {{ t('common.itemError', { name: p.name || p.id, err: p.error }) }}
    </div>
    <div class="hint">{{ t('plugins.footerHint') }}</div>
  </section>
</template>