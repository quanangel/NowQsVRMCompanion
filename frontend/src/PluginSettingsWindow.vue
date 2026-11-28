<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import * as PluginService from '../bindings/nowqsvrmcompanion/pluginservice'
import * as WindowService from '../bindings/nowqsvrmcompanion/windowservice'
import type { PluginInfo } from '../bindings/nowqsvrmcompanion/models'

const pluginId = new URLSearchParams(window.location.search).get('plugin') ?? ''
const plugin = ref<PluginInfo | null>(null)
const values = reactive<Record<string, string>>({})
const actionValues = reactive<Record<string, string>>({})
const busy = ref(false)
const note = ref('')
const error = ref('')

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
      error.value = '插件不存在或已卸载'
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
    error.value = `读取插件失败：${e}`
  }
}

async function toggleEnabled() {
  if (!plugin.value) return
  const target = plugin.value.enabled
  try {
    await PluginService.SetEnabled(plugin.value.id, target)
    flash(target ? '已启用' : '已禁用')
  } catch (e) {
    plugin.value.enabled = !target
    error.value = `切换失败：${e}`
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
      error.value = `快捷键 ${failed.accelerator} 注册失败（可能被其他程序占用）`
    } else {
      flash('已保存')
    }
    await load()
  } catch (e) {
    error.value = `保存失败：${e}`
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
})
</script>

<template>
  <div class="settings-window">
    <div class="settings">
      <div class="settings-header" title="按住标题栏可拖动窗口">
        <span class="chat-title">{{ plugin?.name || '插件设置' }}</span>
        <span v-if="note" class="settings-note">{{ note }}</span>
        <button class="icon-btn" title="关闭" @click="close">×</button>
      </div>

      <div v-if="plugin" class="settings-body" @pointerdown.stop>
        <section class="sec">
          <h3>插件</h3>
          <div class="hint">{{ plugin.description || plugin.id }} · v{{ plugin.version }}</div>
          <div class="row">
            <label class="check">
              <input type="checkbox" v-model="plugin.enabled" :disabled="busy || !!plugin.error" @change="toggleEnabled" />
              启用插件
            </label>
            <button v-if="plugin.panel" class="mini-btn" :disabled="busy" @click="openPanel">打开面板</button>
            <span v-if="plugin.error" class="hint" style="color: #ffb4b4">{{ plugin.error }}</span>
          </div>
          <div class="hint">
            命令：{{ (plugin.commands ?? []).map((c) => '/' + c.name).join(' ') || '无' }}
          </div>
        </section>

        <section class="sec">
          <h3>主界面与快捷键</h3>
          <label class="check" :title="(plugin.toolbar ?? []).length ? '' : '该插件未声明工具栏按钮'">
            <input
              type="checkbox"
              v-model="plugin.showInToolbar"
              :disabled="busy || !!plugin.error || !(plugin.toolbar ?? []).length"
            />
            在主界面按钮组显示
          </label>
          <div class="field">
            <label>快捷键</label>
            <input v-model="plugin.shortcut" :disabled="busy || !!plugin.error" placeholder="留空不绑定，例如 Ctrl+Alt+1" />
          </div>
          <div class="hint">
            每个插件在主界面最多显示 1 个按钮（取第一条工具栏声明）；快捷键触发同一默认动作。
          </div>
        </section>

        <section v-if="(plugin.shortcutActions ?? []).length > 0" class="sec">
          <h3>动作快捷键</h3>
          <div v-for="a in plugin.shortcutActions ?? []" :key="a.id" class="field">
            <label>{{ a.name }}</label>
            <input
              v-model="actionValues[a.id]"
              :disabled="busy || !!plugin.error"
              :placeholder="a.default ? `默认 ${a.default}，留空解绑` : '留空不绑定，例如 Ctrl+Alt+1'"
            />
          </div>
          <div class="hint">插件声明的全局动作快捷键；保存后立即生效，被占用时提示，插件禁用时自动注销。</div>
        </section>

        <section v-if="(plugin.configFields ?? []).length > 0" class="sec">
          <h3>配置</h3>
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
              :placeholder="f.secret ? '已加密（留空不变）' : f.default || f.description"
            />
          </div>
        </section>

        <div class="row">
          <button class="mini-btn" :disabled="busy" @click="save">保存</button>
          <button class="mini-btn" :disabled="busy" @click="close">关闭</button>
        </div>
        <div v-if="error" class="hint" style="color: #ffb4b4">{{ error }}</div>
      </div>

      <div v-else class="settings-body">
        <div class="hint">{{ error || '加载中…' }}</div>
      </div>
    </div>
  </div>
</template>
