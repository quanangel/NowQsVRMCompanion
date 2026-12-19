<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import * as PluginService from '../bindings/nowqsvrmcompanion/internal/plugin/pluginservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/internal/window/windowservice'
import type { PluginInfo } from '../bindings/nowqsvrmcompanion/internal/plugin/models'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const pluginId = new URLSearchParams(window.location.search).get('plugin') ?? ''
const plugin = ref<PluginInfo | null>(null)
const values = reactive<Record<string, string>>({})
const actionValues = reactive<Record<string, string>>({})
const busy = ref(false)
const note = ref('')
const error = ref('')
const unsubs: Array<() => void> = []

function flash(msg: string) {
  note.value = msg
  window.setTimeout(() => {
    if (note.value === msg) note.value = ''
  }, 2500)
}

async function load() {
  error.value = ''
  try {
    const list = (await PluginService.ListPlugins()) ?? []
    plugin.value = list.find((p) => p.id === pluginId) ?? null
    if (!plugin.value) {
      error.value = t('plugins.ps.notFound')
      return
    }
    for (const f of plugin.value.configFields ?? []) {
      const current = plugin.value.config?.[f.key] ?? ''
      values[f.key] = f.secret && current === 'encrypted' ? '' : current
    }
    for (const a of plugin.value.shortcutActions ?? []) {
      actionValues[a.id] = a.accelerator ?? ''
    }
  } catch (e) {
    error.value = t('plugins.readFailed', { err: e })
  }
}

// 清单双语文案活刷新（语言切换/插件变更）：只更新展示元数据（名称/描述/配置标签/动作名），
// 保留正在编辑的 values/actionValues，免语言切换清掉未保存输入。
async function refreshMeta() {
  try {
    const list = (await PluginService.ListPlugins()) ?? []
    const p = list.find((x) => x.id === pluginId) ?? null
    if (p) plugin.value = p
  } catch {
    /* 保持当前 */
  }
}

async function toggleEnabled() {
  if (!plugin.value) return
  const target = plugin.value.enabled
  try {
    await PluginService.SetEnabled(plugin.value.id, target)
    flash(target ? t('plugins.ps.enabled') : t('plugins.ps.disabled'))
  } catch (e) {
    plugin.value.enabled = !target
    error.value = t('plugins.ps.toggleFailed', { err: e })
  }
}

async function save() {
  const p = plugin.value
  if (!p) return
  busy.value = true
  error.value = ''
  try {
    if ((p.configFields ?? []).length > 0) {
      const cfg: Record<string, string> = {}
      for (const f of p.configFields ?? []) {
        const raw = (values[f.key] ?? '').trim()
        cfg[f.key] = f.secret ? (raw ? raw : 'encrypted') : raw
      }
      await PluginService.SavePluginConfig(p.id, cfg)
    }
    const statuses = await PluginService.SetPluginUI(p.id, !!p.showInToolbar, p.shortcut ?? '')
    let all = statuses ?? []
    if ((p.shortcutActions ?? []).length > 0) {
      const st2 = await PluginService.SetPluginActionShortcuts(p.id, { ...actionValues })
      all = [...all, ...(st2 ?? [])]
    }
    const failed = all.find((s) => !s.ok)
    if (failed) {
      error.value = t('plugins.ps.scFailed', { acc: failed.accelerator })
    } else {
      flash(t('settings.flash.saved'))
    }
    await load()
  } catch (e) {
    error.value = t('settings.flash.saveFailed', { err: e })
  } finally {
    busy.value = false
  }
}

function openPanel() {
  if (plugin.value?.panel) void PluginService.OpenPanel(plugin.value.id)
}

function close() {
  void WindowService.HidePluginSettings(pluginId)
}

onMounted(() => {
  void load()
  unsubs.push(Events.On('plugins:changed', () => void refreshMeta()))
  unsubs.push(Events.On('config:changed', () => void refreshMeta()))
})

onBeforeUnmount(() => {
  for (const off of unsubs) off()
})
</script>

<template>
  <div class="settings-window plugin-settings-window">
    <div class="settings">
      <div class="settings-header" :title="t('settings.dragHint')">
        <span class="chat-title">{{ plugin?.name || t('plugins.ps.title') }}</span>
        <span v-if="note" class="settings-note">{{ note }}</span>
        <button class="icon-btn" :title="t('common.close')" @click="close">×</button>
      </div>

      <div v-if="plugin" class="settings-body" @pointerdown.stop>
        <section class="sec">
          <h3>{{ t('plugins.ps.section') }}</h3>
          <div class="hint">{{ plugin.description || plugin.id }} · v{{ plugin.version }}</div>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="plugin.enabled" :disabled="busy || !!plugin.error" @change="toggleEnabled" />
              {{ t('plugins.ps.enable') }}
            </label>
            <button v-if="plugin.panel" class="mini-btn" :disabled="busy" @click="openPanel">{{ t('plugins.ps.openPanel') }}</button>
            <span v-if="plugin.error" class="hint" style="color: #ffb4b4">{{ plugin.error }}</span>
          </div>
          <div class="hint">{{ t('plugins.ps.commands', { list: (plugin.commands ?? []).map((c) => '/' + c.name).join(' ') || t('plugins.ps.none') }) }}</div>
        </section>

        <section class="sec">
          <h3>{{ t('plugins.ps.uiSection') }}</h3>
          <label class="check" :title="(plugin.toolbar ?? []).length ? '' : t('plugins.ps.noToolbar')">
            <input
              type="checkbox"
              v-model="plugin.showInToolbar"
              :disabled="busy || !!plugin.error || !(plugin.toolbar ?? []).length"
            />
            {{ t('plugins.ps.showInToolbar') }}
          </label>
          <div class="field">
            <label>{{ t('plugins.ps.shortcut') }}</label>
            <input v-model="plugin.shortcut" :disabled="busy || !!plugin.error" :placeholder="t('plugins.ps.scPlaceholder')" />
          </div>
          <div class="hint">{{ t('plugins.ps.uiHint') }}</div>
        </section>

        <section v-if="(plugin.shortcutActions ?? []).length > 0" class="sec">
          <h3>{{ t('plugins.ps.actionsSection') }}</h3>
          <div v-for="a in plugin.shortcutActions ?? []" :key="a.id" class="field">
            <label>{{ a.name }}</label>
            <input
              v-model="actionValues[a.id]"
              :disabled="busy || !!plugin.error"
              :placeholder="a.default ? t('plugins.ps.actionPlaceholder', { acc: a.default }) : t('plugins.ps.scPlaceholder')"
            />
          </div>
          <div class="hint">{{ t('plugins.ps.actionsHint') }}</div>
        </section>

        <section v-if="(plugin.configFields ?? []).length > 0" class="sec">
          <h3>{{ t('plugins.ps.configSection') }}</h3>
          <div v-for="f in plugin.configFields ?? []" :key="f.key" class="field">
            <label>{{ f.label || f.key }}</label>
            <select v-if="f.type === 'select'" v-model="values[f.key]" :disabled="busy">
              <option v-for="opt in f.options ?? []" :key="opt" :value="opt">{{ opt }}</option>
            </select>
            <input
              v-else-if="f.type === 'bool'"
              type="checkbox"
              :checked="values[f.key] === 'true'"
              :disabled="busy"
              @change="values[f.key] = ($event.target as HTMLInputElement).checked ? 'true' : 'false'"
            />
            <input
              v-else
              v-model="values[f.key]"
              :type="f.secret ? 'password' : (f.type === 'number' ? 'number' : 'text')"
              :disabled="busy"
              :placeholder="f.secret ? t('plugins.ps.secretPlaceholder') : f.default || f.description"
            />
          </div>
        </section>

        <div class="row">
          <button class="mini-btn" :disabled="busy" @click="save">{{ t('settings.save') }}</button>
          <button class="mini-btn" :disabled="busy" @click="close">{{ t('common.close') }}</button>
        </div>
        <div v-if="error" class="hint" style="color: #ffb4b4">{{ error }}</div>
      </div>

      <div v-else class="settings-body">
        <div class="hint">{{ error || t('suggest.loading') }}</div>
      </div>
    </div>
  </div>
</template>
